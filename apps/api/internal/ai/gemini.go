package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/account"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/auth"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/budget"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/category"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/config"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/savings"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/transaction"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ActionButton struct {
	Label        string `json:"label"`
	CallbackData string `json:"callback_data"`
}

type AgentReply struct {
	Text    string         `json:"text"`
	Buttons []ActionButton `json:"buttons,omitempty"`
}

type Service struct {
	pool       *pgxpool.Pool
	cfg        *config.Config
	httpClient *http.Client
	authSvc    *auth.Service
	accountSvc *account.Service
	catSvc     *category.Service
	txSvc      *transaction.Service
	budgetSvc  *budget.Service
	savingsSvc *savings.Service
}

func NewService(
	pool *pgxpool.Pool,
	cfg *config.Config,
	authSvc *auth.Service,
	accountSvc *account.Service,
	catSvc *category.Service,
	txSvc *transaction.Service,
	budgetSvc *budget.Service,
	savingsSvc *savings.Service,
) *Service {
	return &Service{
		pool:       pool,
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 45 * time.Second},
		authSvc:    authSvc,
		accountSvc: accountSvc,
		catSvc:     catSvc,
		txSvc:      txSvc,
		budgetSvc:  budgetSvc,
		savingsSvc: savingsSvc,
	}
}

func (s *Service) checkQuota(ctx context.Context, userID uuid.UUID) error {
	var dailyLimit, monthlyLimit int
	if err := s.pool.QueryRow(ctx, `SELECT daily_request_limit, monthly_token_limit FROM users WHERE id = $1`, userID).Scan(&dailyLimit, &monthlyLimit); err != nil {
		return err
	}
	nowLocal := time.Now().In(s.cfg.Location)
	dayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, s.cfg.Location)
	monthStart := time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, s.cfg.Location)

	var dailyReqs, monthlyTokens int
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM ai_usage_logs WHERE user_id = $1 AND created_at >= $2`, userID, dayStart.UTC()).Scan(&dailyReqs)
	if dailyReqs >= dailyLimit {
		return fmt.Errorf("limite diário de requisições de IA atingido (%d/%d)", dailyReqs, dailyLimit)
	}
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(input_tokens + output_tokens), 0) FROM ai_usage_logs WHERE user_id = $1 AND created_at >= $2`, userID, monthStart.UTC()).Scan(&monthlyTokens)
	if monthlyTokens >= monthlyLimit {
		return fmt.Errorf("limite mensal de tokens de IA atingido")
	}
	return nil
}

func (s *Service) logUsage(ctx context.Context, userID uuid.UUID, feature string, inTok, outTok int, details map[string]any) {
	raw, _ := json.Marshal(details)
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO ai_usage_logs (user_id, feature, model, input_tokens, output_tokens, details)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, userID, feature, s.cfg.GeminiModel, inTok, outTok, raw)
}

type geminiRequest struct {
	SystemInstruction *geminiContent   `json:"systemInstruction,omitempty"`
	Contents          []geminiContent  `json:"contents"`
	Tools             []geminiTool     `json:"tools,omitempty"`
	GenerationConfig  *geminiGenConfig `json:"generationConfig,omitempty"`
}

type geminiGenConfig struct {
	Temperature      *float64       `json:"temperature,omitempty"`
	ResponseMimeType string         `json:"responseMimeType,omitempty"`
	ResponseSchema   map[string]any `json:"responseSchema,omitempty"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFuncDecl `json:"functionDeclarations"`
}

type geminiFuncDecl struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiPart struct {
	Text             string              `json:"text,omitempty"`
	Thought          bool                `json:"thought,omitempty"`
	ThoughtSignature string              `json:"thoughtSignature,omitempty"`
	InlineData       *geminiInlineData   `json:"inlineData,omitempty"`
	FunctionCall     *geminiFuncCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiFuncResponse `json:"functionResponse,omitempty"`
}

type geminiFuncCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type geminiFuncResponse struct {
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type geminiResponse struct {
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
	} `json:"usageMetadata"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (s *Service) callGemini(ctx context.Context, req geminiRequest) (*geminiResponse, error) {
	if s.cfg.GeminiAPIKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY não configurada")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent", s.cfg.GeminiModel)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-goog-api-key", s.cfg.GeminiAPIKey)

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var parsed geminiResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("gemini decode error (%d): %s", resp.StatusCode, string(respBytes))
	}
	if resp.StatusCode >= 400 || parsed.Error != nil {
		msg := string(respBytes)
		if parsed.Error != nil {
			msg = parsed.Error.Message
		}
		return nil, fmt.Errorf("gemini api error (%d): %s", resp.StatusCode, msg)
	}
	return &parsed, nil
}

func agentTools() []geminiTool {
	return []geminiTool{{
		FunctionDeclarations: []geminiFuncDecl{
			{
				Name:        "log_transaction",
				Description: "Registra uma despesa, receita, reembolso ou compra parcelada. Pode ser chamada múltiplas vezes no mesmo turno se o usuário mencionar mais de um gasto.",
				Parameters: map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"type":                  map[string]any{"type": "STRING", "enum": []string{"expense", "income"}},
						"is_reimbursement":      map[string]any{"type": "BOOLEAN", "description": "true quando for estorno ou reembolso de um gasto (ex: amigo pagou metade do almoço)"},
						"amount_cents":          map[string]any{"type": "INTEGER", "description": "Valor em centavos (ex: 45,90 -> 4590)"},
						"description":           map[string]any{"type": "STRING", "description": "Descrição curta e limpa"},
						"category_slug":         map[string]any{"type": "STRING", "description": "Slug exato de uma categoria do usuário"},
						"account_name_or_alias": map[string]any{"type": "STRING", "description": "Nome ou apelido da conta/cartão/vale (ex: vr, nubank, pix)"},
						"occurred_at":           map[string]any{"type": "STRING", "description": "Data YYYY-MM-DD"},
						"installments":          map[string]any{"type": "INTEGER", "description": "Quantidade de parcelas (default 1)"},
						"amount_is_total":       map[string]any{"type": "BOOLEAN", "description": "Se installments > 1: true se amount_cents for o valor total, false se for o valor de cada parcela"},
						"confidence":            map[string]any{"type": "NUMBER", "description": "Confiança de 0.0 a 1.0"},
					},
					"required": []string{"type", "amount_cents", "description", "category_slug", "occurred_at", "confidence"},
				},
			},
			{
				Name:        "get_spending_summary",
				Description: "Consulta soma de despesas ou receitas em um período, opcionalmente filtrando por categoria ou conta.",
				Parameters: map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"start_date":    map[string]any{"type": "STRING", "description": "YYYY-MM-DD"},
						"end_date":      map[string]any{"type": "STRING", "description": "YYYY-MM-DD"},
						"category_slug": map[string]any{"type": "STRING"},
						"account_name":  map[string]any{"type": "STRING"},
						"type":          map[string]any{"type": "STRING", "enum": []string{"expense", "income"}},
					},
					"required": []string{"start_date", "end_date"},
				},
			},
			{
				Name:        "get_budget_status",
				Description: "Verifica quanto já foi gasto vs o orçamento mensal das categorias.",
				Parameters: map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"month_ref":     map[string]any{"type": "STRING", "description": "YYYY-MM"},
						"category_slug": map[string]any{"type": "STRING"},
					},
					"required": []string{"month_ref"},
				},
			},
			{
				Name:        "get_account_balances",
				Description: "Consulta saldo atual das contas correntes, carteiras, vales VA/VR e fatura aberta/próxima dos cartões de crédito.",
				Parameters: map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"account_type": map[string]any{"type": "STRING", "enum": []string{"checking", "wallet", "credit_card", "benefit_card"}},
					},
				},
			},
			{
				Name:        "search_transactions",
				Description: "Busca lançamentos específicos (ex: maior gasto da semana, última compra na Amazon).",
				Parameters: map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"start_date": map[string]any{"type": "STRING", "description": "YYYY-MM-DD"},
						"end_date":   map[string]any{"type": "STRING", "description": "YYYY-MM-DD"},
						"query":      map[string]any{"type": "STRING"},
						"order_by":   map[string]any{"type": "STRING", "enum": []string{"date_desc", "amount_desc"}},
						"limit":      map[string]any{"type": "INTEGER"},
					},
				},
			},
			{
				Name:        "manage_savings_goal",
				Description: "Registra aporte (deposit), resgate (withdraw) ou consulta status (status) de caixinhas/reservas de economia.",
				Parameters: map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"action":               map[string]any{"type": "STRING", "enum": []string{"deposit", "withdraw", "status"}},
						"goal_name_or_alias":   map[string]any{"type": "STRING"},
						"amount_cents":         map[string]any{"type": "INTEGER"},
						"source_account_alias": map[string]any{"type": "STRING"},
					},
					"required": []string{"action"},
				},
			},
		},
	}}
}

func (s *Service) HandleMessage(ctx context.Context, userID uuid.UUID, text, source string) (*AgentReply, error) {
	if err := s.checkQuota(ctx, userID); err != nil {
		return &AgentReply{Text: "⚠️ " + err.Error()}, nil
	}

	start := time.Now()
	now := time.Now().In(s.cfg.Location)
	todayStr := now.Format("2006-01-02")

	cats, _ := s.catSvc.List(ctx, userID, "")
	accs, _ := s.accountSvc.ListWithBalances(ctx, userID, false)
	goals, _ := s.savingsSvc.List(ctx, userID, false)
	prefs, _ := s.authSvc.GetUserPreferences(ctx, userID)

	var catLines []string
	for _, c := range cats {
		catLines = append(catLines, fmt.Sprintf("- %s (%s, %s)", c.Slug, c.Name, c.Type))
	}
	var accLines []string
	for _, a := range accs {
		sub := ""
		if a.Subtype != nil && *a.Subtype != "" {
			sub = "/" + *a.Subtype
		}
		accLines = append(accLines, fmt.Sprintf("- %s (tipo:%s%s, aliases:%s)", a.Name, a.Type, sub, strings.Join(a.Aliases, ",")))
	}
	var goalLines []string
	for _, g := range goals {
		goalLines = append(goalLines, fmt.Sprintf("- %s (aliases:%s)", g.Name, strings.Join(g.Aliases, ",")))
	}

	sysPrompt := fmt.Sprintf(`Você é o assistente financeiro pessoal do JFinance (PT-BR).
Data atual (America/Sao_Paulo): %s (%s).

Contas disponíveis do usuário:
%s

Categorias disponíveis (use sempre o slug exato):
%s

Caixinhas/Reservas:
%s

Regras obrigatórias:
1. NUNCA invente cálculos matemáticos. Para qualquer consulta financeira, chame as ferramentas apropriadas.
2. Se o usuário mencionar um gasto/receita SEM informar o valor (ex: "paguei a internet"), NÃO chame log_transaction; pergunte qual foi o valor.
3. Para compras parceladas (ex: "tênis 4x de 125 no nubank"), chame log_transaction com installments=4, amount_cents=12500, amount_is_total=false. Se disser "notebook 3000 em 10x", use installments=10, amount_cents=300000, amount_is_total=true.
4. Para reembolsos (ex: "meu amigo me mandou 50 do almoço no pix"), use type="income", is_reimbursement=true e a categoria da despesa original.
5. Respostas curtas, escaneáveis, em português do Brasil, usando R$ com vírgula (ex: R$ 38,50). Não use asteriscos (**) de Markdown na resposta; use apenas texto simples e emojis.`,
		todayStr, now.Weekday().String(),
		strings.Join(accLines, "\n"),
		strings.Join(catLines, "\n"),
		strings.Join(goalLines, "\n"),
	)

	contents := []geminiContent{
		{Role: "user", Parts: []geminiPart{{Text: text}}},
	}

	temp := 0.1
	var totalIn, totalOut int
	var toolNames []string
	var createdTxIDs []uuid.UUID
	var createdGroupIDs []uuid.UUID
	var ambiguousButtons []ActionButton

	for step := 0; step < 6; step++ {
		toolsToUse := agentTools()
		if step == 5 {
			// Force final natural-language answer on the last turn
			toolsToUse = nil
		}
		resp, err := s.callGemini(ctx, geminiRequest{
			SystemInstruction: &geminiContent{Parts: []geminiPart{{Text: sysPrompt}}},
			Contents:          contents,
			Tools:             toolsToUse,
			GenerationConfig:  &geminiGenConfig{Temperature: &temp},
		})
		if err != nil {
			return nil, err
		}
		totalIn += resp.UsageMetadata.PromptTokenCount
		totalOut += resp.UsageMetadata.CandidatesTokenCount

		if len(resp.Candidates) == 0 {
			break
		}
		modelContent := resp.Candidates[0].Content
		modelContent.Role = "model"
		contents = append(contents, modelContent)

		var calls []geminiFuncCall
		var replyTexts []string
		for _, p := range modelContent.Parts {
			if p.FunctionCall != nil {
				calls = append(calls, *p.FunctionCall)
			}
			if !p.Thought && strings.TrimSpace(p.Text) != "" {
				replyTexts = append(replyTexts, strings.TrimSpace(p.Text))
			}
		}

		if len(calls) == 0 {
			s.logUsage(ctx, userID, featureFromTools(toolNames), totalIn, totalOut, map[string]any{
				"tool_calls": toolNames,
				"latency_ms": time.Since(start).Milliseconds(),
			})
			reply := &AgentReply{Text: strings.Join(replyTexts, "\n")}
			reply.Buttons = buildActionButtons(createdTxIDs, createdGroupIDs, ambiguousButtons)
			return reply, nil
		}

		var responseParts []geminiPart
		for _, fc := range calls {
			toolNames = append(toolNames, fc.Name)
			result, txID, grpID, ambBtns := s.executeTool(ctx, userID, source, text, fc, accs, cats, prefs, now)
			if txID != uuid.Nil {
				createdTxIDs = append(createdTxIDs, txID)
			}
			if grpID != uuid.Nil {
				createdGroupIDs = append(createdGroupIDs, grpID)
			}
			if len(ambBtns) > 0 {
				ambiguousButtons = append(ambiguousButtons, ambBtns...)
			}
			responseParts = append(responseParts, geminiPart{
				FunctionResponse: &geminiFuncResponse{
					Name:     fc.Name,
					Response: result,
				},
			})
		}
		contents = append(contents, geminiContent{
			Role:  "user",
			Parts: responseParts,
		})
	}

	s.logUsage(ctx, userID, featureFromTools(toolNames), totalIn, totalOut, map[string]any{
		"tool_calls": toolNames,
		"latency_ms": time.Since(start).Milliseconds(),
	})
	return &AgentReply{
		Text:    "✅ Ação processada!",
		Buttons: buildActionButtons(createdTxIDs, createdGroupIDs, ambiguousButtons),
	}, nil
}

func featureFromTools(tools []string) string {
	for _, t := range tools {
		if t == "log_transaction" || t == "manage_savings_goal" {
			return "chat_parse"
		}
	}
	return "chat_analytics"
}

func buildActionButtons(txIDs, grpIDs []uuid.UUID, ambiguous []ActionButton) []ActionButton {
	if len(ambiguous) > 0 {
		return ambiguous
	}
	if len(grpIDs) == 1 && len(txIDs) == 0 {
		return []ActionButton{
			{Label: "✅ Ok", CallbackData: "ok:" + grpIDs[0].String()},
			{Label: "🗑️ Desfazer", CallbackData: "undogrp:" + grpIDs[0].String()},
		}
	}
	if len(txIDs) == 1 && len(grpIDs) == 0 {
		id := txIDs[0].String()
		return []ActionButton{
			{Label: "✅ Ok", CallbackData: "ok:" + id},
			{Label: "✏️ Categoria", CallbackData: "cat:" + id},
			{Label: "🗑️ Desfazer", CallbackData: "undo:" + id},
		}
	}
	if len(txIDs) > 1 {
		// Multiple items in one message
		shortIDs := make([]string, 0, len(txIDs))
		for _, id := range txIDs {
			shortIDs = append(shortIDs, id.String())
		}
		joined := strings.Join(shortIDs, ",")
		// Telegram callback_data max 64 bytes; if too long, undo only first or keep compact
		if len("undom:")+len(joined) <= 64 {
			return []ActionButton{
				{Label: "✅ Ok", CallbackData: "ok:batch"},
				{Label: "🗑️ Desfazer tudo", CallbackData: "undom:" + joined},
			}
		}
		return []ActionButton{
			{Label: "✅ Ok", CallbackData: "ok:batch"},
		}
	}
	return nil
}

func (s *Service) executeTool(
	ctx context.Context,
	userID uuid.UUID,
	source string,
	rawInput string,
	fc geminiFuncCall,
	accs []account.Account,
	cats []category.Category,
	prefs auth.Preferences,
	now time.Time,
) (map[string]any, uuid.UUID, uuid.UUID, []ActionButton) {
	switch fc.Name {
	case "log_transaction":
		return s.toolLogTransaction(ctx, userID, source, rawInput, fc.Args, accs, cats, prefs, now)
	case "get_spending_summary":
		return s.toolGetSpendingSummary(ctx, userID, fc.Args, accs), uuid.Nil, uuid.Nil, nil
	case "get_budget_status":
		return s.toolGetBudgetStatus(ctx, userID, fc.Args, now), uuid.Nil, uuid.Nil, nil
	case "get_account_balances":
		return s.toolGetAccountBalances(ctx, userID, fc.Args), uuid.Nil, uuid.Nil, nil
	case "search_transactions":
		return s.toolSearchTransactions(ctx, userID, fc.Args), uuid.Nil, uuid.Nil, nil
	case "manage_savings_goal":
		return s.toolManageSavingsGoal(ctx, userID, source, fc.Args, accs, now), uuid.Nil, uuid.Nil, nil
	default:
		return map[string]any{"error": "ferramenta desconhecida"}, uuid.Nil, uuid.Nil, nil
	}
}

func (s *Service) toolLogTransaction(
	ctx context.Context,
	userID uuid.UUID,
	source string,
	rawInput string,
	args map[string]any,
	accs []account.Account,
	cats []category.Category,
	prefs auth.Preferences,
	now time.Time,
) (map[string]any, uuid.UUID, uuid.UUID, []ActionButton) {
	if len(accs) == 0 {
		return map[string]any{"error": "Usuário ainda não cadastrou nenhuma conta/cartão no Web App."}, uuid.Nil, uuid.Nil, nil
	}

	txType := strArg(args, "type")
	if txType != "income" {
		txType = "expense"
	}
	amountCents := int64Arg(args, "amount_cents")
	if amountCents <= 0 {
		return map[string]any{"error": "Valor inválido"}, uuid.Nil, uuid.Nil, nil
	}
	desc := strArg(args, "description")
	if desc == "" {
		desc = "Lançamento"
	}
	isReimb := boolArg(args, "is_reimbursement")
	confidence := floatArg(args, "confidence", 0.9)
	installments := int(int64Arg(args, "installments"))
	if installments < 1 {
		installments = 1
	}
	amountIsTotal := boolArg(args, "amount_is_total")

	occDate := now
	if dStr := strArg(args, "occurred_at"); dStr != "" {
		if parsed, err := time.Parse("2006-01-02", dStr); err == nil {
			occDate = parsed
		}
	}

	// Resolve category
	var catID *uuid.UUID
	catName := "Sem categoria"
	catSlug := strArg(args, "category_slug")
	for _, c := range cats {
		if strings.EqualFold(c.Slug, catSlug) {
			id := c.ID
			catID = &id
			catName = c.Name
			break
		}
	}

	// Resolve account
	accHint := strArg(args, "account_name_or_alias")
	matches := account.ResolveByNameOrAlias(accs, accHint)
	var chosenAcc *account.Account
	ambiguous := false
	var candidateAccs []account.Account

	if len(matches) == 1 {
		chosenAcc = &matches[0]
	} else if len(matches) > 1 {
		// Try user defaults
		for i := range matches {
			if matches[i].ID.String() == prefs.DefaultCreditCard || matches[i].ID.String() == prefs.DefaultCheckingAccount {
				chosenAcc = &matches[i]
				break
			}
		}
		if chosenAcc == nil {
			chosenAcc = &matches[0]
			ambiguous = true
			candidateAccs = matches
		}
	} else {
		// Fallback to default checking or first account
		for i := range accs {
			if accs[i].ID.String() == prefs.DefaultCheckingAccount {
				chosenAcc = &accs[i]
				break
			}
		}
		if chosenAcc == nil {
			chosenAcc = &accs[0]
		}
	}

	status := "confirmed"
	if confidence < 0.70 || ambiguous {
		status = "pending_review"
	}

	meta := map[string]any{"raw_input": rawInput}
	confPtr := &confidence

	if installments > 1 {
		totalCents := amountCents
		if !amountIsTotal {
			totalCents = amountCents * int64(installments)
		}
		grp, err := s.txSvc.CreateInstallments(ctx, transaction.CreateInstallmentInput{
			UserID:            userID,
			AccountID:         chosenAcc.ID,
			CategoryID:        catID,
			Description:       desc,
			TotalCents:        totalCents,
			TotalInstallments: int16(installments),
			FirstOccurredAt:   occDate,
			Source:            source,
			Status:            status,
			AIConfidence:      confPtr,
			Metadata:          meta,
		})
		if err != nil {
			return map[string]any{"error": err.Error()}, uuid.Nil, uuid.Nil, nil
		}
		return map[string]any{
			"status":             status,
			"installment_group":  grp.ID.String(),
			"description":        desc,
			"total_cents":        totalCents,
			"total_installments": installments,
			"installment_cents":  grp.InstallmentCents,
			"account":            chosenAcc.Name,
			"category":           catName,
			"occurred_at":        occDate.Format("2006-01-02"),
		}, uuid.Nil, grp.ID, nil
	}

	tx, err := s.txSvc.Create(ctx, transaction.CreateInput{
		UserID:          userID,
		AccountID:       chosenAcc.ID,
		CategoryID:      catID,
		Type:            txType,
		IsReimbursement: isReimb,
		AmountCents:     amountCents,
		Description:     desc,
		OccurredAt:      occDate,
		Source:          source,
		Status:          status,
		AIConfidence:    confPtr,
		Metadata:        meta,
	})
	if err != nil {
		return map[string]any{"error": err.Error()}, uuid.Nil, uuid.Nil, nil
	}

	var ambBtns []ActionButton
	if ambiguous && len(candidateAccs) > 1 {
		for _, ca := range candidateAccs {
			cb := "pickacc:" + tx.ID.String() + ":" + ca.ID.String()
			if len(cb) <= 64 {
				ambBtns = append(ambBtns, ActionButton{
					Label:        "💳 " + ca.Name,
					CallbackData: cb,
				})
			}
		}
	}

	return map[string]any{
		"status":           status,
		"transaction_id":   tx.ID.String(),
		"type":             txType,
		"is_reimbursement": isReimb,
		"amount_cents":     amountCents,
		"description":      desc,
		"account":          chosenAcc.Name,
		"category":         catName,
		"occurred_at":      occDate.Format("2006-01-02"),
		"ambiguous_account": ambiguous,
	}, tx.ID, uuid.Nil, ambBtns
}

func (s *Service) toolGetSpendingSummary(ctx context.Context, userID uuid.UUID, args map[string]any, accs []account.Account) map[string]any {
	startDate := strArg(args, "start_date")
	endDate := strArg(args, "end_date")
	txType := strArg(args, "type")
	if txType != "income" {
		txType = "expense"
	}
	catSlug := strArg(args, "category_slug")
	accName := strArg(args, "account_name")

	where := []string{"t.user_id = $1", "t.occurred_at >= $2::date", "t.occurred_at <= $3::date"}
	qArgs := []any{userID, startDate, endDate}
	idx := 4

	if catSlug != "" {
		where = append(where, fmt.Sprintf("LOWER(c.slug) = LOWER($%d)", idx))
		qArgs = append(qArgs, catSlug)
		idx++
	}
	if accName != "" {
		matches := account.ResolveByNameOrAlias(accs, accName)
		if len(matches) > 0 {
			where = append(where, fmt.Sprintf("t.account_id = $%d", idx))
			qArgs = append(qArgs, matches[0].ID)
			idx++
		}
	}

	var totalCents int64
	var count int
	if txType == "expense" {
		sql := fmt.Sprintf(`
			SELECT GREATEST(0, COALESCE(SUM(CASE
				WHEN t.type = 'expense' THEN t.amount_cents
				WHEN t.type = 'income' AND t.is_reimbursement = true THEN -t.amount_cents
				ELSE 0
			END), 0)),
			COUNT(*) FILTER (WHERE t.type = 'expense')
			FROM transactions t
			LEFT JOIN categories c ON c.id = t.category_id
			WHERE %s AND (t.type = 'expense' OR (t.type = 'income' AND t.is_reimbursement = true))
		`, strings.Join(where, " AND "))
		_ = s.pool.QueryRow(ctx, sql, qArgs...).Scan(&totalCents, &count)
	} else {
		sql := fmt.Sprintf(`
			SELECT COALESCE(SUM(t.amount_cents), 0), COUNT(*)
			FROM transactions t
			LEFT JOIN categories c ON c.id = t.category_id
			WHERE %s AND t.type = 'income' AND t.is_reimbursement = false
		`, strings.Join(where, " AND "))
		_ = s.pool.QueryRow(ctx, sql, qArgs...).Scan(&totalCents, &count)
	}

	return map[string]any{
		"start_date":  startDate,
		"end_date":    endDate,
		"type":        txType,
		"total_cents": totalCents,
		"count":       count,
	}
}

func (s *Service) toolGetBudgetStatus(ctx context.Context, userID uuid.UUID, args map[string]any, now time.Time) map[string]any {
	monthRef := strArg(args, "month_ref")
	if len(monthRef) != 7 {
		monthRef = now.Format("2006-01")
	}
	catSlug := strArg(args, "category_slug")
	budgets, err := s.budgetSvc.ListBudgets(ctx, userID, monthRef)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	out := make([]map[string]any, 0)
	for _, b := range budgets {
		if catSlug != "" && !strings.EqualFold(b.CategorySlug, catSlug) {
			continue
		}
		out = append(out, map[string]any{
			"category":        b.CategoryName,
			"slug":            b.CategorySlug,
			"spent_cents":     b.SpentCents,
			"limit_cents":     b.LimitCents,
			"remaining_cents": b.LimitCents - b.SpentCents,
			"percent_used":    math.Round(b.PercentUsed*10) / 10,
		})
	}
	return map[string]any{"month_ref": monthRef, "budgets": out}
}

func (s *Service) toolGetAccountBalances(ctx context.Context, userID uuid.UUID, args map[string]any) map[string]any {
	accType := strArg(args, "account_type")
	accs, err := s.accountSvc.ListWithBalances(ctx, userID, false)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	out := make([]map[string]any, 0)
	for _, a := range accs {
		if accType != "" && a.Type != accType {
			continue
		}
		item := map[string]any{
			"name":                  a.Name,
			"type":                  a.Type,
			"current_balance_cents": a.CurrentBalanceCents,
		}
		if a.Subtype != nil {
			item["subtype"] = *a.Subtype
		}
		if a.Type == "credit_card" {
			item["open_invoice_month"] = a.OpenInvoiceMonth
			item["open_invoice_cents"] = a.OpenInvoiceCents
			item["next_invoice_month"] = a.NextInvoiceMonth
			item["next_invoice_cents"] = a.NextInvoiceCents
		}
		out = append(out, item)
	}
	return map[string]any{"accounts": out}
}

func (s *Service) toolSearchTransactions(ctx context.Context, userID uuid.UUID, args map[string]any) map[string]any {
	limit := int(int64Arg(args, "limit"))
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	orderBy := "t.occurred_at DESC, t.created_at DESC"
	if strArg(args, "order_by") == "amount_desc" {
		orderBy = "t.amount_cents DESC"
	}

	where := []string{"t.user_id = $1"}
	qArgs := []any{userID}
	idx := 2
	if sd := strArg(args, "start_date"); sd != "" {
		where = append(where, fmt.Sprintf("t.occurred_at >= $%d::date", idx))
		qArgs = append(qArgs, sd)
		idx++
	}
	if ed := strArg(args, "end_date"); ed != "" {
		where = append(where, fmt.Sprintf("t.occurred_at <= $%d::date", idx))
		qArgs = append(qArgs, ed)
		idx++
	}
	if q := strArg(args, "query"); q != "" {
		// Match both raw ILIKE and punctuation-stripped lowercase (e.g. "mcdonalds" matches "McDonald's" / "Mc Donalds")
		cleanQ := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, category.NormalizeText(q))
		where = append(where, fmt.Sprintf("(t.description ILIKE $%d OR regexp_replace(lower(t.description), '[^a-z0-9]', '', 'g') LIKE $%d)", idx, idx+1))
		qArgs = append(qArgs, "%"+q+"%", "%"+cleanQ+"%")
		idx += 2
	}

	sql := fmt.Sprintf(`
		SELECT t.description, t.amount_cents, t.type, t.occurred_at, a.name, COALESCE(c.name, 'Sem categoria')
		FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		LEFT JOIN categories c ON c.id = t.category_id
		WHERE %s
		ORDER BY %s
		LIMIT %d
	`, strings.Join(where, " AND "), orderBy, limit)

	rows, err := s.pool.Query(ctx, sql, qArgs...)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	defer rows.Close()

	items := make([]map[string]any, 0)
	var totalCents int64
	for rows.Next() {
		var desc, txType, accName, catName string
		var amt int64
		var occ time.Time
		if err := rows.Scan(&desc, &amt, &txType, &occ, &accName, &catName); err == nil {
			totalCents += amt
			items = append(items, map[string]any{
				"description":  desc,
				"amount_cents": amt,
				"type":         txType,
				"occurred_at":  occ.Format("2006-01-02"),
				"account":      accName,
				"category":     catName,
			})
		}
	}
	return map[string]any{
		"count":        len(items),
		"total_cents":  totalCents,
		"transactions": items,
	}
}

func (s *Service) toolManageSavingsGoal(ctx context.Context, userID uuid.UUID, source string, args map[string]any, accs []account.Account, now time.Time) map[string]any {
	action := strArg(args, "action")
	goalHint := strArg(args, "goal_name_or_alias")

	if action == "status" {
		goals, err := s.savingsSvc.List(ctx, userID, false)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		out := make([]map[string]any, 0)
		for _, g := range goals {
			out = append(out, map[string]any{
				"name":             g.Name,
				"current_cents":    g.CurrentCents,
				"target_cents":     g.TargetCents,
				"progress_percent": math.Round(g.ProgressPercent*10) / 10,
			})
		}
		return map[string]any{"savings_goals": out}
	}

	goal, err := s.savingsSvc.ResolveByNameOrAlias(ctx, userID, goalHint)
	if err != nil || goal == nil {
		return map[string]any{"error": "Caixinha não encontrada. Crie-a primeiro na tela Caixinhas & Metas."}
	}
	amount := int64Arg(args, "amount_cents")
	if amount <= 0 {
		return map[string]any{"error": "Valor inválido"}
	}
	var srcAccID *uuid.UUID
	if srcHint := strArg(args, "source_account_alias"); srcHint != "" {
		matches := account.ResolveByNameOrAlias(accs, srcHint)
		if len(matches) > 0 {
			id := matches[0].ID
			srcAccID = &id
		}
	}

	mv, updatedGoal, err := s.savingsSvc.AddMovement(ctx, savings.MovementInput{
		UserID:      userID,
		GoalID:      goal.ID,
		AccountID:   srcAccID,
		Type:        action,
		AmountCents: amount,
		OccurredAt:  now,
		Source:      source,
	})
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{
		"movement_id":      mv.ID.String(),
		"goal_name":        updatedGoal.Name,
		"action":           action,
		"amount_cents":     amount,
		"new_balance_cents": updatedGoal.CurrentCents,
		"progress_percent": math.Round(updatedGoal.ProgressPercent*10) / 10,
	}
}

type BatchItemInput struct {
	Index       int    `json:"index"`
	Description string `json:"description"`
	AmountCents int64  `json:"amount_cents"`
	Type        string `json:"type"`
}

type BatchItemResult struct {
	Index            int     `json:"index"`
	CategorySlug     string  `json:"category_slug"`
	CleanDescription string  `json:"clean_description"`
	Confidence       float64 `json:"confidence"`
}

// CategorizeBatch sends up to 40 items per Gemini call using Structured Outputs.
func (s *Service) CategorizeBatch(ctx context.Context, userID uuid.UUID, items []BatchItemInput, cats []category.Category) ([]BatchItemResult, error) {
	if len(items) == 0 || s.cfg.GeminiAPIKey == "" {
		return nil, nil
	}
	if err := s.checkQuota(ctx, userID); err != nil {
		return nil, err
	}

	var catList []string
	for _, c := range cats {
		catList = append(catList, fmt.Sprintf("%s (%s, %s)", c.Slug, c.Name, c.Type))
	}

	results := make([]BatchItemResult, 0, len(items))
	const chunkSize = 40
	for start := 0; start < len(items); start += chunkSize {
		end := start + chunkSize
		if end > len(items) {
			end = len(items)
		}
		chunk := items[start:end]
		chunkJSON, _ := json.Marshal(chunk)

		prompt := fmt.Sprintf(`Categorize as transações bancárias abaixo usando EXCLUSIVAMENTE um dos slugs válidos.
Limpe nomes técnicos de extrato (ex: "PG *UBER TRIP" -> "Uber").

Categorias válidas:
%s

Transações:
%s`, strings.Join(catList, "\n"), string(chunkJSON))

		temp := 0.0
		t0 := time.Now()
		resp, err := s.callGemini(ctx, geminiRequest{
			Contents: []geminiContent{{Role: "user", Parts: []geminiPart{{Text: prompt}}}},
			GenerationConfig: &geminiGenConfig{
				Temperature:      &temp,
				ResponseMimeType: "application/json",
				ResponseSchema: map[string]any{
					"type": "ARRAY",
					"items": map[string]any{
						"type": "OBJECT",
						"properties": map[string]any{
							"index":             map[string]any{"type": "INTEGER"},
							"category_slug":     map[string]any{"type": "STRING"},
							"clean_description": map[string]any{"type": "STRING"},
							"confidence":        map[string]any{"type": "NUMBER"},
						},
						"required": []string{"index", "category_slug", "clean_description", "confidence"},
					},
				},
			},
		})
		if err != nil {
			return results, err
		}
		s.logUsage(ctx, userID, "import_categorize", resp.UsageMetadata.PromptTokenCount, resp.UsageMetadata.CandidatesTokenCount, map[string]any{
			"batch_size": len(chunk),
			"latency_ms": time.Since(t0).Milliseconds(),
		})

		if len(resp.Candidates) > 0 && len(resp.Candidates[0].Content.Parts) > 0 {
			raw := resp.Candidates[0].Content.Parts[0].Text
			var chunkRes []BatchItemResult
			if err := json.Unmarshal([]byte(raw), &chunkRes); err == nil {
				results = append(results, chunkRes...)
			}
		}
	}
	return results, nil
}

type PDFTransactionResult struct {
	OccurredAt   string  `json:"occurred_at"`
	Description  string  `json:"description"`
	AmountCents  int64   `json:"amount_cents"`
	Type         string  `json:"type"`
	CategorySlug string  `json:"category_slug"`
	Confidence   float64 `json:"confidence"`
}

// ExtractPDFTransactions uses Gemini multimodal Structured Outputs to extract transactions from bank/credit card PDF statements.
func (s *Service) ExtractPDFTransactions(ctx context.Context, userID uuid.UUID, pdfData []byte, accountType string, cats []category.Category) ([]PDFTransactionResult, error) {
	if len(pdfData) == 0 || s.cfg.GeminiAPIKey == "" {
		return nil, fmt.Errorf("PDF vazio ou GEMINI_API_KEY não configurada")
	}
	if err := s.checkQuota(ctx, userID); err != nil {
		return nil, err
	}

	var catList []string
	for _, c := range cats {
		catList = append(catList, fmt.Sprintf("%s (%s, %s)", c.Slug, c.Name, c.Type))
	}

	prompt := fmt.Sprintf(`Extraia TODOS os lançamentos financeiros (compras, despesas, tarifas/IOF e eventuais estornos/receitas) deste PDF de fatura/extrato bancário brasileiro.
Tipo da conta de destino: %s.

Regras obrigatórias:
1. Retorne apenas transações reais do detalhamento. IGNORE linhas de resumo ("Saldo Anterior", "Total Desta Fatura", "VALOR TOTAL"), ofertas de parcelamento de fatura e linhas de "PAGAMENTO DE FATURA" (pois pagamento de fatura não é receita nem despesa).
2. Deduza o ano correto das datas DD/MM usando a data de vencimento/período da fatura (formato YYYY-MM-DD). Se uma taxa (ex: IOF DESPESA NO EXTERIOR) não tiver data própria, use a data da compra imediatamente acima.
3. Converta valores em reais para centavos inteiros positivos (ex: R$ 88,05 -> 8805). Use type="expense" para gastos/tarifas e type="income" apenas para estornos/créditos reais.
4. Para cada item, escolha o melhor category_slug da lista abaixo:
%s`, accountType, strings.Join(catList, "\n"))

	temp := 0.0
	t0 := time.Now()
	resp, err := s.callGemini(ctx, geminiRequest{
		Contents: []geminiContent{{
			Role: "user",
			Parts: []geminiPart{
				{
					InlineData: &geminiInlineData{
						MimeType: "application/pdf",
						Data:     base64.StdEncoding.EncodeToString(pdfData),
					},
				},
				{Text: prompt},
			},
		}},
		GenerationConfig: &geminiGenConfig{
			Temperature:      &temp,
			ResponseMimeType: "application/json",
			ResponseSchema: map[string]any{
				"type": "ARRAY",
				"items": map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"occurred_at":   map[string]any{"type": "STRING"},
						"description":   map[string]any{"type": "STRING"},
						"amount_cents":  map[string]any{"type": "INTEGER"},
						"type":          map[string]any{"type": "STRING", "enum": []string{"expense", "income"}},
						"category_slug": map[string]any{"type": "STRING"},
						"confidence":    map[string]any{"type": "NUMBER"},
					},
					"required": []string{"occurred_at", "description", "amount_cents", "type", "category_slug", "confidence"},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	s.logUsage(ctx, userID, "import_pdf", resp.UsageMetadata.PromptTokenCount, resp.UsageMetadata.CandidatesTokenCount, map[string]any{
		"pdf_bytes":  len(pdfData),
		"latency_ms": time.Since(t0).Milliseconds(),
	})

	if len(resp.Candidates) == 0 {
		return nil, fmt.Errorf("nenhuma resposta retornada pelo Gemini")
	}
	var raw string
	for _, p := range resp.Candidates[0].Content.Parts {
		if !p.Thought && strings.TrimSpace(p.Text) != "" {
			raw = p.Text
			break
		}
	}
	var out []PDFTransactionResult
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("erro ao decodificar JSON do PDF: %w", err)
	}
	return out, nil
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

type chatReq struct {
	Message string `json:"message" binding:"required"`
}

func (h *Handler) Chat(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req chatReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Mensagem é obrigatória")
		return
	}
	reply, err := h.svc.HandleMessage(c.Request.Context(), userID, req.Message, "manual")
	if err != nil {
		httputil.WriteError(c, http.StatusBadGateway, "AI_ERROR", err.Error())
		return
	}
	c.JSON(http.StatusOK, reply)
}

func strArg(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func boolArg(m map[string]any, key string) bool {
	if v, ok := m[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

func int64Arg(m map[string]any, key string) int64 {
	if v, ok := m[key]; ok {
		switch n := v.(type) {
		case float64:
			return int64(math.Round(n))
		case int64:
			return n
		case int:
			return int64(n)
		}
	}
	return 0
}

func floatArg(m map[string]any, key string, def float64) float64 {
	if v, ok := m[key]; ok {
		if f, ok := v.(float64); ok {
			return f
		}
	}
	return def
}
