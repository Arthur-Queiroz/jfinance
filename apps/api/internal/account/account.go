package account

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/category"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Account struct {
	ID                  uuid.UUID `json:"id"`
	UserID              uuid.UUID `json:"user_id"`
	Name                string    `json:"name"`
	Type                string    `json:"type"`
	Subtype             *string   `json:"subtype,omitempty"`
	InitialCents        int64     `json:"initial_cents"`
	ClosingDay          *int16    `json:"closing_day,omitempty"`
	DueDay              *int16    `json:"due_day,omitempty"`
	Aliases             []string  `json:"aliases"`
	IsArchived          bool      `json:"is_archived"`
	CreatedAt           time.Time `json:"created_at"`
	CurrentBalanceCents int64     `json:"current_balance_cents"`
	OpenInvoiceCents    int64     `json:"open_invoice_cents,omitempty"`
	NextInvoiceCents    int64     `json:"next_invoice_cents,omitempty"`
	OpenInvoiceMonth    string    `json:"open_invoice_month,omitempty"`
	NextInvoiceMonth    string    `json:"next_invoice_month,omitempty"`
}

type Service struct {
	pool *pgxpool.Pool
	loc  *time.Location
}

func NewService(pool *pgxpool.Pool, loc *time.Location) *Service {
	return &Service{pool: pool, loc: loc}
}

// ComputeInvoiceMonth returns 'YYYY-MM' for a credit card transaction based on closing_day.
// If day(occurredAt) < closingDay => same month; else => next month.
func ComputeInvoiceMonth(occurredAt time.Time, closingDay int16) string {
	y, m, d := occurredAt.Date()
	if int16(d) < closingDay {
		return fmt.Sprintf("%04d-%02d", y, int(m))
	}
	next := time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC)
	return fmt.Sprintf("%04d-%02d", next.Year(), int(next.Month()))
}

// AddMonthsToYYYYMM adds n months to a 'YYYY-MM' string.
func AddMonthsToYYYYMM(ym string, n int) string {
	t, err := time.Parse("2006-01", ym)
	if err != nil {
		return ym
	}
	next := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	return fmt.Sprintf("%04d-%02d", next.Year(), int(next.Month()))
}

func (s *Service) ListWithBalances(ctx context.Context, userID uuid.UUID, includeArchived bool) ([]Account, error) {
	query := `
		SELECT id, user_id, name, type, subtype, initial_cents, closing_day, due_day, aliases, is_archived, created_at
		FROM accounts
		WHERE user_id = $1
	`
	if !includeArchived {
		query += ` AND is_archived = false`
	}
	query += ` ORDER BY CASE type WHEN 'checking' THEN 1 WHEN 'wallet' THEN 2 WHEN 'benefit_card' THEN 3 WHEN 'credit_card' THEN 4 END, name ASC`

	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	accounts := make([]Account, 0)
	for rows.Next() {
		var a Account
		if err := rows.Scan(
			&a.ID, &a.UserID, &a.Name, &a.Type, &a.Subtype,
			&a.InitialCents, &a.ClosingDay, &a.DueDay, &a.Aliases,
			&a.IsArchived, &a.CreatedAt,
		); err != nil {
			return nil, err
		}
		if a.Aliases == nil {
			a.Aliases = []string{}
		}
		accounts = append(accounts, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	now := time.Now().In(s.loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	for i := range accounts {
		a := &accounts[i]
		if a.Type == "credit_card" {
			closing := int16(1)
			if a.ClosingDay != nil {
				closing = *a.ClosingDay
			}
			openMonth := ComputeInvoiceMonth(today, closing)
			nextMonth := AddMonthsToYYYYMM(openMonth, 1)
			a.OpenInvoiceMonth = openMonth
			a.NextInvoiceMonth = nextMonth

			a.OpenInvoiceCents, _ = s.invoiceTotal(ctx, userID, a.ID, openMonth)
			a.NextInvoiceCents, _ = s.invoiceTotal(ctx, userID, a.ID, nextMonth)
			// For credit card, current_balance_cents represents current open invoice (positive debt).
			a.CurrentBalanceCents = a.OpenInvoiceCents
		} else {
			bal, err := s.accountBalance(ctx, userID, a.ID, a.InitialCents)
			if err == nil {
				a.CurrentBalanceCents = bal
			}
		}
	}

	return accounts, nil
}

func (s *Service) accountBalance(ctx context.Context, userID, accountID uuid.UUID, initialCents int64) (int64, error) {
	var delta int64
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(
			CASE
				WHEN account_id = $2 AND type = 'income' THEN amount_cents
				WHEN account_id = $2 AND type = 'expense' THEN -amount_cents
				WHEN account_id = $2 AND type = 'transfer' AND metadata->>'savings_direction' = 'in' THEN amount_cents
				WHEN account_id = $2 AND type = 'transfer' THEN -amount_cents
				WHEN transfer_account_id = $2 AND type = 'transfer' AND COALESCE(metadata->>'savings_direction', '') <> 'in' THEN amount_cents
				ELSE 0
			END
		), 0)
		FROM transactions
		WHERE user_id = $1 AND (account_id = $2 OR transfer_account_id = $2)
	`, userID, accountID).Scan(&delta)
	if err != nil {
		return initialCents, err
	}
	return initialCents + delta, nil
}

func (s *Service) invoiceTotal(ctx context.Context, userID, accountID uuid.UUID, invoiceMonth string) (int64, error) {
	var total int64
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(
			CASE
				WHEN type = 'expense' THEN amount_cents
				WHEN type = 'income' THEN -amount_cents
				ELSE 0
			END
		), 0)
		FROM transactions
		WHERE user_id = $1 AND account_id = $2 AND invoice_month = $3
	`, userID, accountID, invoiceMonth).Scan(&total)
	if err != nil {
		return 0, err
	}
	if total < 0 {
		return 0, nil
	}
	return total, nil
}

func (s *Service) GetByID(ctx context.Context, userID, id uuid.UUID) (*Account, error) {
	var a Account
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, name, type, subtype, initial_cents, closing_day, due_day, aliases, is_archived, created_at
		FROM accounts WHERE id = $1 AND user_id = $2
	`, id, userID).Scan(
		&a.ID, &a.UserID, &a.Name, &a.Type, &a.Subtype,
		&a.InitialCents, &a.ClosingDay, &a.DueDay, &a.Aliases,
		&a.IsArchived, &a.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if a.Aliases == nil {
		a.Aliases = []string{}
	}
	return &a, nil
}

// ResolveByNameOrAlias finds matching accounts for a chat input like "vr", "nubank", "pix", "credito".
// Returns all matching accounts so the caller can disambiguate using defaults or inline buttons.
func ResolveByNameOrAlias(accounts []Account, query string) []Account {
	q := category.NormalizeText(query)
	if q == "" {
		return nil
	}

	// Exact name or alias match first
	exact := make([]Account, 0)
	for _, a := range accounts {
		if a.IsArchived {
			continue
		}
		if category.NormalizeText(a.Name) == q {
			exact = append(exact, a)
			continue
		}
		if a.Subtype != nil && category.NormalizeText(*a.Subtype) == q {
			exact = append(exact, a)
			continue
		}
		for _, alias := range a.Aliases {
			if category.NormalizeText(alias) == q {
				exact = append(exact, a)
				break
			}
		}
	}
	if len(exact) > 0 {
		return exact
	}

	// Substring match on name/aliases
	partial := make([]Account, 0)
	for _, a := range accounts {
		if a.IsArchived {
			continue
		}
		normName := category.NormalizeText(a.Name)
		if strings.Contains(normName, q) || strings.Contains(q, normName) {
			partial = append(partial, a)
			continue
		}
		for _, alias := range a.Aliases {
			na := category.NormalizeText(alias)
			if na != "" && (strings.Contains(na, q) || strings.Contains(q, na)) {
				partial = append(partial, a)
				break
			}
		}
	}
	if len(partial) > 0 {
		return partial
	}

	// Generic payment method hints
	var targetType string
	var targetSubtype string
	switch {
	case strings.Contains(q, "credito") || strings.Contains(q, "cartao"):
		targetType = "credit_card"
	case strings.Contains(q, "pix") || strings.Contains(q, "debito") || strings.Contains(q, "conta"):
		targetType = "checking"
	case strings.Contains(q, "dinheiro") || strings.Contains(q, "carteira"):
		targetType = "wallet"
	case q == "vr" || strings.Contains(q, "refeicao"):
		targetType = "benefit_card"
		targetSubtype = "vr"
	case q == "va" || strings.Contains(q, "alimentacao"):
		targetType = "benefit_card"
		targetSubtype = "va"
	}

	if targetType != "" {
		byType := make([]Account, 0)
		for _, a := range accounts {
			if a.IsArchived || a.Type != targetType {
				continue
			}
			if targetSubtype != "" && (a.Subtype == nil || category.NormalizeText(*a.Subtype) != targetSubtype) {
				continue
			}
			byType = append(byType, a)
		}
		return byType
	}

	return nil
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) List(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	includeArchived := c.Query("include_archived") == "true"
	accs, err := h.svc.ListWithBalances(c.Request.Context(), userID, includeArchived)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar contas")
		return
	}
	c.JSON(http.StatusOK, gin.H{"accounts": accs})
}

type createAccountReq struct {
	Name         string   `json:"name" binding:"required"`
	Type         string   `json:"type" binding:"required"`
	Subtype      *string  `json:"subtype"`
	InitialCents int64    `json:"initial_cents"`
	ClosingDay   *int16   `json:"closing_day"`
	DueDay       *int16   `json:"due_day"`
	Aliases      []string `json:"aliases"`
}

func (h *Handler) Create(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req createAccountReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos para conta")
		return
	}
	switch req.Type {
	case "checking", "wallet", "credit_card", "benefit_card":
	default:
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Tipo de conta inválido")
		return
	}
	if req.Type == "credit_card" {
		if req.ClosingDay == nil || req.DueDay == nil || *req.ClosingDay < 1 || *req.ClosingDay > 31 || *req.DueDay < 1 || *req.DueDay > 31 {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Cartão de crédito exige closing_day e due_day entre 1 e 31")
			return
		}
	}
	if req.Type == "benefit_card" && req.Subtype != nil {
		sub := strings.ToLower(strings.TrimSpace(*req.Subtype))
		if sub != "va" && sub != "vr" && sub != "" {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Subtipo de benefício deve ser 'va' ou 'vr'")
			return
		}
		req.Subtype = &sub
	}
	aliases := cleanAliases(req.Aliases)

	var a Account
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		INSERT INTO accounts (user_id, name, type, subtype, initial_cents, closing_day, due_day, aliases)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, user_id, name, type, subtype, initial_cents, closing_day, due_day, aliases, is_archived, created_at
	`, userID, strings.TrimSpace(req.Name), req.Type, req.Subtype, req.InitialCents, req.ClosingDay, req.DueDay, aliases).Scan(
		&a.ID, &a.UserID, &a.Name, &a.Type, &a.Subtype, &a.InitialCents, &a.ClosingDay, &a.DueDay, &a.Aliases, &a.IsArchived, &a.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao criar conta")
		return
	}
	a.CurrentBalanceCents = a.InitialCents
	c.JSON(http.StatusCreated, a)
}

type updateAccountReq struct {
	Name       *string   `json:"name"`
	Subtype    *string   `json:"subtype"`
	ClosingDay *int16    `json:"closing_day"`
	DueDay     *int16    `json:"due_day"`
	Aliases    *[]string `json:"aliases"`
	IsArchived *bool     `json:"is_archived"`
}

func (h *Handler) Update(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	id, ok := httputil.ParseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req updateAccountReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos")
		return
	}

	cur, err := h.svc.GetByID(c.Request.Context(), userID, id)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Conta não encontrada")
		return
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		cur.Name = strings.TrimSpace(*req.Name)
	}
	if req.Subtype != nil {
		sub := strings.ToLower(strings.TrimSpace(*req.Subtype))
		cur.Subtype = &sub
	}
	if req.ClosingDay != nil {
		if *req.ClosingDay < 1 || *req.ClosingDay > 31 {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "closing_day deve estar entre 1 e 31")
			return
		}
		cur.ClosingDay = req.ClosingDay
	}
	if req.DueDay != nil {
		if *req.DueDay < 1 || *req.DueDay > 31 {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "due_day deve estar entre 1 e 31")
			return
		}
		cur.DueDay = req.DueDay
	}
	if req.Aliases != nil {
		cur.Aliases = cleanAliases(*req.Aliases)
	}
	if req.IsArchived != nil {
		cur.IsArchived = *req.IsArchived
	}

	err = h.svc.pool.QueryRow(c.Request.Context(), `
		UPDATE accounts
		SET name = $1, subtype = $2, closing_day = $3, due_day = $4, aliases = $5, is_archived = $6
		WHERE id = $7 AND user_id = $8
		RETURNING id, user_id, name, type, subtype, initial_cents, closing_day, due_day, aliases, is_archived, created_at
	`, cur.Name, cur.Subtype, cur.ClosingDay, cur.DueDay, cur.Aliases, cur.IsArchived, id, userID).Scan(
		&cur.ID, &cur.UserID, &cur.Name, &cur.Type, &cur.Subtype, &cur.InitialCents, &cur.ClosingDay, &cur.DueDay, &cur.Aliases, &cur.IsArchived, &cur.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao atualizar conta")
		return
	}
	c.JSON(http.StatusOK, cur)
}

func cleanAliases(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{})
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}
