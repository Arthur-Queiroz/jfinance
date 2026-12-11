package importer

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/account"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/ai"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/category"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ParsedRow struct {
	OccurredAt   string
	Description  string
	AmountCents  int64
	Type         string // expense or income
	ExternalHash string
	RawLine      string
}

type PreviewItem struct {
	Index               int        `json:"index"`
	OccurredAt          string     `json:"occurred_at"`
	Description         string     `json:"description"`
	OriginalDescription string     `json:"original_description"`
	AmountCents         int64      `json:"amount_cents"`
	Type                string     `json:"type"`
	ExternalHash        string     `json:"external_hash"`
	IsDuplicate         bool       `json:"is_duplicate"`
	DuplicateReason     string     `json:"duplicate_reason,omitempty"`
	DuplicateMatchID    *uuid.UUID `json:"duplicate_match_id,omitempty"`
	SuggestedCategoryID *uuid.UUID `json:"suggested_category_id,omitempty"`
	Confidence          float64    `json:"confidence"`
	CategorizedBy       string     `json:"categorized_by"`
}

type ImportBatch struct {
	ID           uuid.UUID `json:"id"`
	UserID       uuid.UUID `json:"user_id"`
	AccountID    uuid.UUID `json:"account_id"`
	AccountName  string    `json:"account_name"`
	Filename     string    `json:"filename"`
	Format       string    `json:"format"`
	TotalRows    int       `json:"total_rows"`
	ImportedRows int       `json:"imported_rows"`
	SkippedDups  int       `json:"skipped_dups"`
	CreatedAt    time.Time `json:"created_at"`
}

type Service struct {
	pool       *pgxpool.Pool
	accountSvc *account.Service
	catSvc     *category.Service
	aiSvc      *ai.Service
}

func NewService(pool *pgxpool.Pool, accountSvc *account.Service, catSvc *category.Service, aiSvc *ai.Service) *Service {
	return &Service{
		pool:       pool,
		accountSvc: accountSvc,
		catSvc:     catSvc,
		aiSvc:      aiSvc,
	}
}

// ParseOFX parses standard Brazilian bank OFX (SGML or XML) statements deterministically.
var stmtTrnRe = regexp.MustCompile(`(?is)<STMTTRN>(.*?)</STMTTRN>`)

func ParseOFX(data []byte) ([]ParsedRow, error) {
	content := string(data)
	matches := stmtTrnRe.FindAllStringSubmatch(content, -1)
	rows := make([]ParsedRow, 0, len(matches))

	for _, m := range matches {
		block := m[1]
		dtPosted := extractOFXTag(block, "DTPOSTED")
		trnAmt := extractOFXTag(block, "TRNAMT")
		memo := extractOFXTag(block, "MEMO")
		name := extractOFXTag(block, "NAME")
		fitID := extractOFXTag(block, "FITID")

		desc := strings.TrimSpace(memo)
		if desc == "" {
			desc = strings.TrimSpace(name)
		}
		if desc == "" {
			desc = "Lançamento OFX"
		}

		dateStr, ok := parseOFXDate(dtPosted)
		if !ok {
			continue
		}
		cents, isNeg, ok := parseAmountToCents(trnAmt)
		if !ok || cents == 0 {
			continue
		}
		txType := "income"
		if isNeg {
			txType = "expense"
		}

		hashSeed := fitID
		if hashSeed == "" {
			hashSeed = fmt.Sprintf("ofx|%s|%d|%s", dateStr, cents, desc)
		}
		rows = append(rows, ParsedRow{
			OccurredAt:   dateStr,
			Description:  desc,
			AmountCents:  cents,
			Type:         txType,
			ExternalHash: sha256Hex(hashSeed),
			RawLine:      strings.TrimSpace(block),
		})
	}
	return rows, nil
}

func extractOFXTag(block, tag string) string {
	re := regexp.MustCompile(`(?i)<` + tag + `>([^<\r\n]+)`)
	m := re.FindStringSubmatch(block)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func parseOFXDate(raw string) (string, bool) {
	digits := ""
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits += string(r)
		}
	}
	if len(digits) < 8 {
		return "", false
	}
	t, err := time.Parse("20060102", digits[:8])
	if err != nil {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

// ParseCSV parses Brazilian and international bank CSV files (Nubank, Inter, Itaú, Bradesco, etc.).
func ParseCSV(data []byte) ([]ParsedRow, error) {
	// Strip UTF-8 BOM if present
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	// Detect delimiter across the first 15 non-empty lines (handles metadata headers like Santander)
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	semiCount, commaCount := 0, 0
	checked := 0
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		semiCount += strings.Count(l, ";")
		commaCount += strings.Count(l, ",")
		checked++
		if checked >= 15 {
			break
		}
	}
	comma := ','
	if semiCount > commaCount {
		comma = ';'
	}

	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, fmt.Errorf("arquivo CSV vazio ou sem lançamentos")
	}

	// Find header row & column indexes
	dateCol, descCol, detailCol, amtCol := -1, -1, -1, -1
	headerRow := 0
	for i, rec := range records {
		if i > 20 {
			break
		}
		dC, dsC, dtC, aC := -1, -1, -1, -1
		for j, cell := range rec {
			norm := category.NormalizeText(cell)
			switch {
			case dC == -1 && (norm == "data" || norm == "date" || strings.Contains(norm, "data")):
				dC = j
			case dsC == -1 && (strings.Contains(norm, "descr") || strings.Contains(norm, "histor") || strings.Contains(norm, "title") || strings.Contains(norm, "estabelecimento") || strings.Contains(norm, "memo") || strings.Contains(norm, "lancamento")):
				dsC = j
			case dtC == -1 && (strings.Contains(norm, "detalhe") || strings.Contains(norm, "complemento")):
				dtC = j
			case aC == -1 && (norm == "valor" || norm == "amount" || strings.Contains(norm, "valor") || strings.Contains(norm, "quantia")):
				aC = j
			}
		}
		if dC != -1 && aC != -1 {
			dateCol, descCol, detailCol, amtCol = dC, dsC, dtC, aC
			headerRow = i
			break
		}
	}
	// Fallback positional: 0=date, 1=desc, 2=amount (or last col)
	if dateCol == -1 || amtCol == -1 {
		dateCol = 0
		descCol = 1
		amtCol = len(records[0]) - 1
		headerRow = 0
	}
	if descCol == -1 {
		for j := range records[headerRow] {
			if j != dateCol && j != amtCol {
				descCol = j
				break
			}
		}
	}

	rows := make([]ParsedRow, 0, len(records)-headerRow-1)
	for i := headerRow + 1; i < len(records); i++ {
		rec := records[i]
		if len(rec) <= dateCol || len(rec) <= amtCol {
			continue
		}
		dateStr, ok := parseFlexibleDate(rec[dateCol])
		if !ok {
			continue
		}
		cents, isNeg, ok := parseAmountToCents(rec[amtCol])
		if !ok || cents == 0 {
			continue
		}
		desc := "Lançamento CSV"
		if descCol >= 0 && descCol < len(rec) && strings.TrimSpace(rec[descCol]) != "" {
			desc = strings.TrimSpace(rec[descCol])
		}
		if detailCol >= 0 && detailCol < len(rec) && strings.TrimSpace(rec[detailCol]) != "" {
			desc = desc + " — " + strings.TrimSpace(rec[detailCol])
		}
		txType := "income"
		if isNeg {
			txType = "expense"
		}
		rawLine := strings.Join(rec, string(comma))
		hashSeed := fmt.Sprintf("csv|%s|%d|%s|%d", dateStr, cents, desc, i)
		rows = append(rows, ParsedRow{
			OccurredAt:   dateStr,
			Description:  desc,
			AmountCents:  cents,
			Type:         txType,
			ExternalHash: sha256Hex(hashSeed),
			RawLine:      rawLine,
		})
	}
	return rows, nil
}

func parseFlexibleDate(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	layouts := []string{"2006-01-02", "02/01/2006", "02-01-2006", "2006/01/02", "02/01/06"}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// parseAmountToCents parses "-45,90", "R$ -1.234,56", "-45.90", "1234.56" into positive cents + isNegative.
func parseAmountToCents(raw string) (int64, bool, bool) {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "R$", "")
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, false, false
	}
	isNeg := false
	if strings.HasPrefix(s, "-") {
		isNeg = true
		s = strings.TrimPrefix(s, "-")
	} else if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		isNeg = true
		s = strings.TrimSuffix(strings.TrimPrefix(s, "("), ")")
	}
	s = strings.TrimPrefix(s, "+")

	// Determine decimal separator
	lastComma := strings.LastIndex(s, ",")
	lastDot := strings.LastIndex(s, ".")
	if lastComma > lastDot {
		// Brazilian format: 1.234,56
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	} else if lastDot > lastComma {
		// US format: 1,234.56
		s = strings.ReplaceAll(s, ",", "")
	}

	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false, false
	}
	cents := int64(math.Round(math.Abs(f) * 100))
	return cents, isNeg, true
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Preview(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	accIDStr := c.PostForm("account_id")
	accID, err := uuid.Parse(accIDStr)
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "account_id inválido")
		return
	}
	acc, err := h.svc.accountSvc.GetByID(c.Request.Context(), userID, accID)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Conta não encontrada")
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Arquivo .csv ou .ofx é obrigatório")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "FILE_ERROR", "Erro ao abrir arquivo")
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, 10<<20)) // 10MB max
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "FILE_ERROR", "Erro ao ler arquivo")
		return
	}

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	ctx := c.Request.Context()
	cats, _ := h.svc.catSvc.List(ctx, userID, "")
	catBySlug := make(map[string]uuid.UUID, len(cats))
	for _, ct := range cats {
		catBySlug[strings.ToLower(ct.Slug)] = ct.ID
	}

	format := "csv"
	var parsed []ParsedRow
	pdfCategories := make(map[int]uuid.UUID)
	pdfConfidences := make(map[int]float64)

	if ext == ".pdf" || bytes.HasPrefix(data, []byte("%PDF")) {
		format = "pdf"
		if h.svc.aiSvc == nil {
			httputil.WriteError(c, http.StatusBadRequest, "AI_UNAVAILABLE", "Importação de PDF requer Gemini configurado")
			return
		}
		pdfRows, pdfErr := h.svc.aiSvc.ExtractPDFTransactions(ctx, userID, data, acc.Type, cats)
		if pdfErr != nil {
			httputil.WriteError(c, http.StatusBadRequest, "PARSE_ERROR", "Erro ao extrair lançamentos do PDF: "+pdfErr.Error())
			return
		}
		parsed = make([]ParsedRow, 0, len(pdfRows))
		for _, pr := range pdfRows {
			if pr.AmountCents <= 0 || len(pr.OccurredAt) < 10 {
				continue
			}
			txType := pr.Type
			if txType != "income" {
				txType = "expense"
			}
			idx := len(parsed)
			hashSeed := fmt.Sprintf("pdf|%s|%d|%s|%d", pr.OccurredAt[:10], pr.AmountCents, strings.TrimSpace(pr.Description), idx)
			parsed = append(parsed, ParsedRow{
				OccurredAt:   pr.OccurredAt[:10],
				Description:  strings.TrimSpace(pr.Description),
				AmountCents:  pr.AmountCents,
				Type:         txType,
				ExternalHash: sha256Hex(hashSeed),
			})
			if cid, ok := catBySlug[strings.ToLower(pr.CategorySlug)]; ok {
				pdfCategories[idx] = cid
			}
			pdfConfidences[idx] = pr.Confidence
		}
	} else if ext == ".ofx" || bytes.Contains(bytes.ToUpper(data[:min(512, len(data))]), []byte("<OFX")) {
		format = "ofx"
		parsed, err = ParseOFX(data)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "PARSE_ERROR", "Erro ao interpretar extrato: "+err.Error())
			return
		}
	} else {
		parsed, err = ParseCSV(data)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "PARSE_ERROR", "Erro ao interpretar extrato: "+err.Error())
			return
		}
	}

	// For credit card CSVs where charges are positive numbers (e.g. Nubank credit CSV),
	// keep negative as income/payment if mixed, or if credit card and positive => expense.
	if acc.Type == "credit_card" && format == "csv" {
		allPos := true
		for _, p := range parsed {
			if p.Type == "expense" {
				allPos = false
				break
			}
		}
		if allPos {
			for i := range parsed {
				parsed[i].Type = "expense"
			}
		}
	}

	items := make([]PreviewItem, len(parsed))
	var uncategorized []ai.BatchItemInput

	for i, row := range parsed {
		item := PreviewItem{
			Index:               i,
			OccurredAt:          row.OccurredAt,
			Description:         row.Description,
			OriginalDescription: row.Description,
			AmountCents:         row.AmountCents,
			Type:                row.Type,
			ExternalHash:        row.ExternalHash,
			CategorizedBy:       "none",
		}

		// 1. Exact external_hash duplicate check
		var existingID uuid.UUID
		err := h.svc.pool.QueryRow(ctx, `
			SELECT id FROM transactions
			WHERE user_id = $1 AND account_id = $2 AND external_hash = $3
			LIMIT 1
		`, userID, accID, row.ExternalHash).Scan(&existingID)
		if err == nil {
			item.IsDuplicate = true
			item.DuplicateReason = "exact_hash"
			idCopy := existingID
			item.DuplicateMatchID = &idCopy
		} else {
			// 2. Heuristic duplicate check (±2 days + same amount_cents)
			var heurID uuid.UUID
			err = h.svc.pool.QueryRow(ctx, `
				SELECT id FROM transactions
				WHERE user_id = $1 AND amount_cents = $2
				  AND occurred_at BETWEEN ($3::date - INTERVAL '2 days') AND ($3::date + INTERVAL '2 days')
				LIMIT 1
			`, userID, row.AmountCents, row.OccurredAt).Scan(&heurID)
			if err == nil {
				item.IsDuplicate = true
				item.DuplicateReason = "heuristic_match"
				idCopy := heurID
				item.DuplicateMatchID = &idCopy
			}
		}

		// 3. Deterministic keyword match first, then PDF Gemini category, then batch Gemini
		if matched := category.MatchByKeywords(cats, row.Type, row.Description); matched != nil {
			idCopy := matched.ID
			item.SuggestedCategoryID = &idCopy
			item.Confidence = 0.95
			item.CategorizedBy = "keywords"
		} else if cid, ok := pdfCategories[i]; ok {
			idCopy := cid
			item.SuggestedCategoryID = &idCopy
			item.Confidence = pdfConfidences[i]
			item.CategorizedBy = "gemini"
		} else if !item.IsDuplicate {
			uncategorized = append(uncategorized, ai.BatchItemInput{
				Index:       i,
				Description: row.Description,
				AmountCents: row.AmountCents,
				Type:        row.Type,
			})
		}

		items[i] = item
	}

	// 4. Gemini batch categorization only for remaining uncategorized items
	if len(uncategorized) > 0 && h.svc.aiSvc != nil {
		aiRes, err := h.svc.aiSvc.CategorizeBatch(ctx, userID, uncategorized, cats)
		if err == nil {
			for _, r := range aiRes {
				if r.Index >= 0 && r.Index < len(items) {
					if cid, ok := catBySlug[strings.ToLower(r.CategorySlug)]; ok {
						idCopy := cid
						items[r.Index].SuggestedCategoryID = &idCopy
					}
					if strings.TrimSpace(r.CleanDescription) != "" {
						items[r.Index].Description = strings.TrimSpace(r.CleanDescription)
					}
					items[r.Index].Confidence = r.Confidence
					items[r.Index].CategorizedBy = "gemini"
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"filename":   fileHeader.Filename,
		"format":     format,
		"account_id": accID,
		"total_rows": len(items),
		"items":      items,
	})
}

type confirmItem struct {
	OccurredAt   string   `json:"occurred_at" binding:"required"`
	Description  string   `json:"description" binding:"required"`
	AmountCents  int64    `json:"amount_cents" binding:"required,gt=0"`
	Type         string   `json:"type" binding:"required"`
	CategoryID   *string  `json:"category_id"`
	ExternalHash string   `json:"external_hash"`
	Confidence   *float64 `json:"confidence"`
	Skip         bool     `json:"skip"`
}

type confirmReq struct {
	AccountID string        `json:"account_id" binding:"required"`
	Filename  string        `json:"filename" binding:"required"`
	Format    string        `json:"format" binding:"required"`
	Items     []confirmItem `json:"items" binding:"required"`
}

func (h *Handler) Confirm(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req confirmReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Payload de confirmação inválido")
		return
	}
	accID, err := uuid.Parse(req.AccountID)
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "account_id inválido")
		return
	}
	acc, err := h.svc.accountSvc.GetByID(c.Request.Context(), userID, accID)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Conta não encontrada")
		return
	}

	ctx := c.Request.Context()
	dbTx, err := h.svc.pool.Begin(ctx)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao iniciar transação")
		return
	}
	defer dbTx.Rollback(ctx)

	var batchID uuid.UUID
	err = dbTx.QueryRow(ctx, `
		INSERT INTO import_batches (user_id, account_id, filename, format, total_rows)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, userID, accID, req.Filename, req.Format, len(req.Items)).Scan(&batchID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao registrar lote de importação")
		return
	}

	imported := 0
	skipped := 0
	for _, it := range req.Items {
		if it.Skip {
			skipped++
			continue
		}
		var catID *uuid.UUID
		if it.CategoryID != nil && *it.CategoryID != "" {
			if parsed, err := uuid.Parse(*it.CategoryID); err == nil {
				catID = &parsed
			}
		}
		var invMonth *string
		if acc.Type == "credit_card" && it.Type != "transfer" {
			if occ, err := time.Parse("2006-01-02", it.OccurredAt); err == nil {
				closing := int16(1)
				if acc.ClosingDay != nil {
					closing = *acc.ClosingDay
				}
				im := account.ComputeInvoiceMonth(occ, closing)
				invMonth = &im
			}
		}
		var extHash *string
		if it.ExternalHash != "" {
			hCopy := it.ExternalHash
			extHash = &hCopy
		}

		metaBytes, _ := json.Marshal(map[string]any{"import_filename": req.Filename})
		tag, err := dbTx.Exec(ctx, `
			INSERT INTO transactions (
				user_id, account_id, category_id, import_batch_id,
				type, is_reimbursement, amount_cents, description, occurred_at,
				invoice_month, source, status, external_hash, ai_confidence, metadata
			) VALUES ($1,$2,$3,$4,$5,false,$6,$7,$8,$9,'import','confirmed',$10,$11,$12)
			ON CONFLICT (user_id, account_id, external_hash) WHERE external_hash IS NOT NULL DO NOTHING
		`, userID, accID, catID, batchID, it.Type, it.AmountCents, strings.TrimSpace(it.Description), it.OccurredAt, invMonth, extHash, it.Confidence, metaBytes)
		if err != nil {
			httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao gravar transações importadas")
			return
		}
		if tag.RowsAffected() > 0 {
			imported++
		} else {
			skipped++
		}
	}

	_, _ = dbTx.Exec(ctx, `UPDATE import_batches SET imported_rows = $1, skipped_dups = $2 WHERE id = $3`, imported, skipped, batchID)
	if err := dbTx.Commit(ctx); err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao confirmar importação")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"batch_id":      batchID,
		"total_rows":    len(req.Items),
		"imported_rows": imported,
		"skipped_dups":  skipped,
	})
}

func (h *Handler) List(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT b.id, b.user_id, b.account_id, a.name, b.filename, b.format,
			b.total_rows, b.imported_rows, b.skipped_dups, b.created_at
		FROM import_batches b
		JOIN accounts a ON a.id = b.account_id
		WHERE b.user_id = $1
		ORDER BY b.created_at DESC
		LIMIT 50
	`, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar importações")
		return
	}
	defer rows.Close()

	out := make([]ImportBatch, 0)
	for rows.Next() {
		var b ImportBatch
		if err := rows.Scan(&b.ID, &b.UserID, &b.AccountID, &b.AccountName, &b.Filename, &b.Format, &b.TotalRows, &b.ImportedRows, &b.SkippedDups, &b.CreatedAt); err == nil {
			out = append(out, b)
		}
	}
	c.JSON(http.StatusOK, gin.H{"imports": out})
}
