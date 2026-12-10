package transaction

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/account"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Transaction struct {
	ID                 uuid.UUID       `json:"id"`
	UserID             uuid.UUID       `json:"user_id"`
	AccountID          uuid.UUID       `json:"account_id"`
	AccountName        string          `json:"account_name,omitempty"`
	AccountType        string          `json:"account_type,omitempty"`
	TransferAccountID  *uuid.UUID      `json:"transfer_account_id,omitempty"`
	CategoryID         *uuid.UUID      `json:"category_id,omitempty"`
	CategoryName       *string         `json:"category_name,omitempty"`
	CategorySlug       *string         `json:"category_slug,omitempty"`
	CategoryColor      *string         `json:"category_color,omitempty"`
	InstallmentGroupID *uuid.UUID      `json:"installment_group_id,omitempty"`
	InstallmentNumber  *int16          `json:"installment_number,omitempty"`
	TotalInstallments  *int16          `json:"total_installments,omitempty"`
	RecurringRuleID    *uuid.UUID      `json:"recurring_rule_id,omitempty"`
	ImportBatchID      *uuid.UUID      `json:"import_batch_id,omitempty"`
	Type               string          `json:"type"`
	IsReimbursement    bool            `json:"is_reimbursement"`
	AmountCents        int64           `json:"amount_cents"`
	Description        string          `json:"description"`
	OccurredAt         string          `json:"occurred_at"`
	InvoiceMonth       *string         `json:"invoice_month,omitempty"`
	Source             string          `json:"source"`
	Status             string          `json:"status"`
	ExternalHash       *string         `json:"external_hash,omitempty"`
	AIConfidence       *float64        `json:"ai_confidence,omitempty"`
	Metadata           json.RawMessage `json:"metadata"`
	CreatedAt          time.Time       `json:"created_at"`
}

type InstallmentGroup struct {
	ID                    uuid.UUID     `json:"id"`
	UserID                uuid.UUID     `json:"user_id"`
	AccountID             uuid.UUID     `json:"account_id"`
	AccountName           string        `json:"account_name,omitempty"`
	CategoryID            *uuid.UUID    `json:"category_id,omitempty"`
	CategoryName          *string       `json:"category_name,omitempty"`
	Description           string        `json:"description"`
	TotalCents            int64         `json:"total_cents"`
	TotalInstallments     int16         `json:"total_installments"`
	FirstOccurredAt       string        `json:"first_occurred_at"`
	PaidInstallments      int           `json:"paid_installments"`
	RemainingInstallments int           `json:"remaining_installments"`
	RemainingCents        int64         `json:"remaining_cents"`
	InstallmentCents      int64         `json:"installment_cents"`
	CreatedAt             time.Time     `json:"created_at"`
	Installments          []Transaction `json:"installments,omitempty"`
}

type CreateInput struct {
	UserID            uuid.UUID
	AccountID         uuid.UUID
	TransferAccountID *uuid.UUID
	CategoryID        *uuid.UUID
	Type              string
	IsReimbursement   bool
	AmountCents       int64
	Description       string
	OccurredAt        time.Time
	Source            string
	Status            string
	ExternalHash      *string
	AIConfidence      *float64
	Metadata          map[string]any
}

type CreateInstallmentInput struct {
	UserID            uuid.UUID
	AccountID         uuid.UUID
	CategoryID        *uuid.UUID
	Description       string
	TotalCents        int64
	TotalInstallments int16
	FirstOccurredAt   time.Time
	Source            string
	Status            string
	AIConfidence      *float64
	Metadata          map[string]any
}

// SplitInstallments divides totalCents into n parts, adding any remainder cents to the 1st installment.
func SplitInstallments(totalCents int64, n int) []int64 {
	if n <= 1 {
		return []int64{totalCents}
	}
	base := totalCents / int64(n)
	rem := totalCents % int64(n)
	parts := make([]int64, n)
	for i := 0; i < n; i++ {
		parts[i] = base
		if i == 0 {
			parts[i] += rem
		}
	}
	return parts
}

type Service struct {
	pool       *pgxpool.Pool
	accountSvc *account.Service
	loc        *time.Location
}

func NewService(pool *pgxpool.Pool, accountSvc *account.Service, loc *time.Location) *Service {
	return &Service{pool: pool, accountSvc: accountSvc, loc: loc}
}

func (s *Service) Create(ctx context.Context, in CreateInput) (*Transaction, error) {
	if in.AmountCents <= 0 {
		return nil, fmt.Errorf("amount_cents must be positive")
	}
	if in.Source == "" {
		in.Source = "manual"
	}
	if in.Status == "" {
		in.Status = "confirmed"
	}

	acc, err := s.accountSvc.GetByID(ctx, in.UserID, in.AccountID)
	if err != nil {
		return nil, fmt.Errorf("account not found: %w", err)
	}

	var invoiceMonth *string
	if acc.Type == "credit_card" && in.Type != "transfer" {
		closing := int16(1)
		if acc.ClosingDay != nil {
			closing = *acc.ClosingDay
		}
		im := account.ComputeInvoiceMonth(in.OccurredAt, closing)
		invoiceMonth = &im
	}

	metaBytes := []byte("{}")
	if in.Metadata != nil {
		if b, err := json.Marshal(in.Metadata); err == nil {
			metaBytes = b
		}
	}

	var tx Transaction
	var occ time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO transactions (
			user_id, account_id, transfer_account_id, category_id,
			type, is_reimbursement, amount_cents, description,
			occurred_at, invoice_month, source, status,
			external_hash, ai_confidence, metadata
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		RETURNING id, user_id, account_id, transfer_account_id, category_id,
			installment_group_id, installment_number, recurring_rule_id, import_batch_id,
			type, is_reimbursement, amount_cents, description, occurred_at,
			invoice_month, source, status, external_hash, ai_confidence, metadata, created_at
	`,
		in.UserID, in.AccountID, in.TransferAccountID, in.CategoryID,
		in.Type, in.IsReimbursement, in.AmountCents, strings.TrimSpace(in.Description),
		in.OccurredAt.Format("2006-01-02"), invoiceMonth, in.Source, in.Status,
		in.ExternalHash, in.AIConfidence, metaBytes,
	).Scan(
		&tx.ID, &tx.UserID, &tx.AccountID, &tx.TransferAccountID, &tx.CategoryID,
		&tx.InstallmentGroupID, &tx.InstallmentNumber, &tx.RecurringRuleID, &tx.ImportBatchID,
		&tx.Type, &tx.IsReimbursement, &tx.AmountCents, &tx.Description, &occ,
		&tx.InvoiceMonth, &tx.Source, &tx.Status, &tx.ExternalHash, &tx.AIConfidence, &tx.Metadata, &tx.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	tx.OccurredAt = occ.Format("2006-01-02")
	tx.AccountName = acc.Name
	tx.AccountType = acc.Type
	return &tx, nil
}

func (s *Service) CreateInstallments(ctx context.Context, in CreateInstallmentInput) (*InstallmentGroup, error) {
	if in.TotalCents <= 0 || in.TotalInstallments < 2 || in.TotalInstallments > 120 {
		return nil, fmt.Errorf("invalid installment parameters")
	}
	if in.Source == "" {
		in.Source = "manual"
	}
	if in.Status == "" {
		in.Status = "confirmed"
	}

	acc, err := s.accountSvc.GetByID(ctx, in.UserID, in.AccountID)
	if err != nil {
		return nil, fmt.Errorf("account not found: %w", err)
	}

	metaBytes := []byte("{}")
	if in.Metadata != nil {
		if b, err := json.Marshal(in.Metadata); err == nil {
			metaBytes = b
		}
	}

	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer dbTx.Rollback(ctx)

	var grp InstallmentGroup
	var firstDate time.Time
	err = dbTx.QueryRow(ctx, `
		INSERT INTO installment_groups (user_id, account_id, category_id, description, total_cents, total_installments, first_occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, user_id, account_id, category_id, description, total_cents, total_installments, first_occurred_at, created_at
	`, in.UserID, in.AccountID, in.CategoryID, strings.TrimSpace(in.Description), in.TotalCents, in.TotalInstallments, in.FirstOccurredAt.Format("2006-01-02")).Scan(
		&grp.ID, &grp.UserID, &grp.AccountID, &grp.CategoryID, &grp.Description, &grp.TotalCents, &grp.TotalInstallments, &firstDate, &grp.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	grp.FirstOccurredAt = firstDate.Format("2006-01-02")
	grp.AccountName = acc.Name

	parts := SplitInstallments(in.TotalCents, int(in.TotalInstallments))
	var baseInvoiceMonth string
	if acc.Type == "credit_card" {
		closing := int16(1)
		if acc.ClosingDay != nil {
			closing = *acc.ClosingDay
		}
		baseInvoiceMonth = account.ComputeInvoiceMonth(in.FirstOccurredAt, closing)
	}

	grp.Installments = make([]Transaction, 0, len(parts))
	for i, partCents := range parts {
		num := int16(i + 1)
		occDate := addMonthsSafe(in.FirstOccurredAt, i)
		var invMonth *string
		if acc.Type == "credit_card" {
			im := account.AddMonthsToYYYYMM(baseInvoiceMonth, i)
			invMonth = &im
		}
		desc := fmt.Sprintf("%s (%d/%d)", strings.TrimSpace(in.Description), num, in.TotalInstallments)

		var t Transaction
		var occ time.Time
		err = dbTx.QueryRow(ctx, `
			INSERT INTO transactions (
				user_id, account_id, category_id, installment_group_id, installment_number,
				type, is_reimbursement, amount_cents, description, occurred_at,
				invoice_month, source, status, ai_confidence, metadata
			) VALUES ($1,$2,$3,$4,$5,'expense',false,$6,$7,$8,$9,$10,$11,$12,$13)
			RETURNING id, user_id, account_id, category_id, installment_group_id, installment_number,
				type, is_reimbursement, amount_cents, description, occurred_at,
				invoice_month, source, status, ai_confidence, metadata, created_at
		`,
			in.UserID, in.AccountID, in.CategoryID, grp.ID, num,
			partCents, desc, occDate.Format("2006-01-02"),
			invMonth, in.Source, in.Status, in.AIConfidence, metaBytes,
		).Scan(
			&t.ID, &t.UserID, &t.AccountID, &t.CategoryID, &t.InstallmentGroupID, &t.InstallmentNumber,
			&t.Type, &t.IsReimbursement, &t.AmountCents, &t.Description, &occ,
			&t.InvoiceMonth, &t.Source, &t.Status, &t.AIConfidence, &t.Metadata, &t.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		t.OccurredAt = occ.Format("2006-01-02")
		t.AccountName = acc.Name
		grp.Installments = append(grp.Installments, t)
	}

	if err := dbTx.Commit(ctx); err != nil {
		return nil, err
	}
	grp.InstallmentCents = parts[0]
	grp.RemainingInstallments = int(in.TotalInstallments)
	grp.RemainingCents = in.TotalCents
	return &grp, nil
}

func addMonthsSafe(d time.Time, months int) time.Time {
	y, m, day := d.Date()
	target := time.Date(y, m+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	lastDay := time.Date(target.Year(), target.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(target.Year(), target.Month(), day, 0, 0, 0, 0, time.UTC)
}

type ListFilter struct {
	UserID       uuid.UUID
	Month        string
	InvoiceMonth string
	AccountID    *uuid.UUID
	CategoryID   *uuid.UUID
	Type         string
	Source       string
	Status       string
	Query        string
	StartDate    string
	EndDate      string
	Limit        int
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]Transaction, error) {
	where := []string{"t.user_id = $1"}
	args := []any{f.UserID}
	idx := 2

	if f.Month != "" && len(f.Month) == 7 {
		where = append(where, fmt.Sprintf("to_char(t.occurred_at, 'YYYY-MM') = $%d", idx))
		args = append(args, f.Month)
		idx++
	}
	if f.InvoiceMonth != "" && len(f.InvoiceMonth) == 7 {
		where = append(where, fmt.Sprintf("t.invoice_month = $%d", idx))
		args = append(args, f.InvoiceMonth)
		idx++
	}
	if f.StartDate != "" {
		where = append(where, fmt.Sprintf("t.occurred_at >= $%d::date", idx))
		args = append(args, f.StartDate)
		idx++
	}
	if f.EndDate != "" {
		where = append(where, fmt.Sprintf("t.occurred_at <= $%d::date", idx))
		args = append(args, f.EndDate)
		idx++
	}
	if f.AccountID != nil {
		where = append(where, fmt.Sprintf("(t.account_id = $%d OR t.transfer_account_id = $%d)", idx, idx))
		args = append(args, *f.AccountID)
		idx++
	}
	if f.CategoryID != nil {
		where = append(where, fmt.Sprintf("t.category_id = $%d", idx))
		args = append(args, *f.CategoryID)
		idx++
	}
	if f.Type != "" {
		where = append(where, fmt.Sprintf("t.type = $%d", idx))
		args = append(args, f.Type)
		idx++
	}
	if f.Source != "" {
		where = append(where, fmt.Sprintf("t.source = $%d", idx))
		args = append(args, f.Source)
		idx++
	}
	if f.Status != "" {
		where = append(where, fmt.Sprintf("t.status = $%d", idx))
		args = append(args, f.Status)
		idx++
	}
	if strings.TrimSpace(f.Query) != "" {
		where = append(where, fmt.Sprintf("t.description ILIKE $%d", idx))
		args = append(args, "%"+strings.TrimSpace(f.Query)+"%")
		idx++
	}

	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	sql := fmt.Sprintf(`
		SELECT t.id, t.user_id, t.account_id, a.name, a.type, t.transfer_account_id,
			t.category_id, c.name, c.slug, c.color,
			t.installment_group_id, t.installment_number, ig.total_installments,
			t.recurring_rule_id, t.import_batch_id,
			t.type, t.is_reimbursement, t.amount_cents, t.description, t.occurred_at,
			t.invoice_month, t.source, t.status, t.external_hash, t.ai_confidence, t.metadata, t.created_at
		FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		LEFT JOIN categories c ON c.id = t.category_id
		LEFT JOIN installment_groups ig ON ig.id = t.installment_group_id
		WHERE %s
		ORDER BY t.occurred_at DESC, t.created_at DESC
		LIMIT %d
	`, strings.Join(where, " AND "), limit)

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Transaction, 0)
	for rows.Next() {
		var t Transaction
		var occ time.Time
		if err := rows.Scan(
			&t.ID, &t.UserID, &t.AccountID, &t.AccountName, &t.AccountType, &t.TransferAccountID,
			&t.CategoryID, &t.CategoryName, &t.CategorySlug, &t.CategoryColor,
			&t.InstallmentGroupID, &t.InstallmentNumber, &t.TotalInstallments,
			&t.RecurringRuleID, &t.ImportBatchID,
			&t.Type, &t.IsReimbursement, &t.AmountCents, &t.Description, &occ,
			&t.InvoiceMonth, &t.Source, &t.Status, &t.ExternalHash, &t.AIConfidence, &t.Metadata, &t.CreatedAt,
		); err != nil {
			return nil, err
		}
		t.OccurredAt = occ.Format("2006-01-02")
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) Delete(ctx context.Context, userID, txID uuid.UUID) (bool, error) {
	// If it belongs to an installment group and was just created via chat undo, caller can delete group or tx.
	tag, err := s.pool.Exec(ctx, `DELETE FROM transactions WHERE id = $1 AND user_id = $2`, txID, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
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
	f := ListFilter{
		UserID:       userID,
		Month:        c.Query("month"),
		InvoiceMonth: c.Query("invoice_month"),
		Type:         c.Query("type"),
		Source:       c.Query("source"),
		Status:       c.Query("status"),
		Query:        c.Query("q"),
		StartDate:    c.Query("start_date"),
		EndDate:      c.Query("end_date"),
	}
	if v := c.Query("account_id"); v != "" {
		if id, err := uuid.Parse(v); err == nil {
			f.AccountID = &id
		}
	}
	if v := c.Query("category_id"); v != "" {
		if id, err := uuid.Parse(v); err == nil {
			f.CategoryID = &id
		}
	}

	txs, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar transações")
		return
	}
	c.JSON(http.StatusOK, gin.H{"transactions": txs})
}

type createTxReq struct {
	AccountID         string  `json:"account_id" binding:"required"`
	TransferAccountID *string `json:"transfer_account_id"`
	CategoryID        *string `json:"category_id"`
	Type              string  `json:"type" binding:"required"`
	IsReimbursement   bool    `json:"is_reimbursement"`
	AmountCents       int64   `json:"amount_cents" binding:"required,gt=0"`
	Description       string  `json:"description" binding:"required"`
	OccurredAt        string  `json:"occurred_at"`
}

func (h *Handler) Create(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req createTxReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos para transação")
		return
	}
	if req.Type != "expense" && req.Type != "income" && req.Type != "transfer" {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Tipo deve ser expense, income ou transfer")
		return
	}
	accID, err := uuid.Parse(req.AccountID)
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "account_id inválido")
		return
	}
	var transferAccID *uuid.UUID
	if req.TransferAccountID != nil && *req.TransferAccountID != "" {
		id, err := uuid.Parse(*req.TransferAccountID)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "transfer_account_id inválido")
			return
		}
		transferAccID = &id
	}
	if req.Type == "transfer" && transferAccID == nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Transferência exige conta de destino")
		return
	}
	var catID *uuid.UUID
	if req.CategoryID != nil && *req.CategoryID != "" {
		id, err := uuid.Parse(*req.CategoryID)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "category_id inválido")
			return
		}
		catID = &id
	}

	occDate := time.Now().In(h.svc.loc)
	if req.OccurredAt != "" {
		parsed, err := time.Parse("2006-01-02", req.OccurredAt)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "occurred_at deve ser YYYY-MM-DD")
			return
		}
		occDate = parsed
	}

	tx, err := h.svc.Create(c.Request.Context(), CreateInput{
		UserID:            userID,
		AccountID:         accID,
		TransferAccountID: transferAccID,
		CategoryID:        catID,
		Type:              req.Type,
		IsReimbursement:   req.IsReimbursement,
		AmountCents:       req.AmountCents,
		Description:       req.Description,
		OccurredAt:        occDate,
		Source:            "manual",
		Status:            "confirmed",
	})
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "CREATE_ERROR", err.Error())
		return
	}
	c.JSON(http.StatusCreated, tx)
}

type updateTxReq struct {
	AccountID       *string `json:"account_id"`
	CategoryID      *string `json:"category_id"`
	AmountCents     *int64  `json:"amount_cents"`
	Description     *string `json:"description"`
	OccurredAt      *string `json:"occurred_at"`
	Status          *string `json:"status"`
	IsReimbursement *bool   `json:"is_reimbursement"`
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
	var req updateTxReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos")
		return
	}

	ctx := c.Request.Context()
	var curAccountID uuid.UUID
	var curCategoryID *uuid.UUID
	var curType, curDesc, curStatus string
	var curAmount int64
	var curOcc time.Time
	var curInvMonth *string
	var curReimb bool

	err := h.svc.pool.QueryRow(ctx, `
		SELECT account_id, category_id, type, amount_cents, description, occurred_at, invoice_month, status, is_reimbursement
		FROM transactions WHERE id = $1 AND user_id = $2
	`, id, userID).Scan(&curAccountID, &curCategoryID, &curType, &curAmount, &curDesc, &curOcc, &curInvMonth, &curStatus, &curReimb)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Transação não encontrada")
		return
	}

	recomputeInvoice := false
	if req.AccountID != nil && *req.AccountID != "" {
		parsed, err := uuid.Parse(*req.AccountID)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "account_id inválido")
			return
		}
		curAccountID = parsed
		recomputeInvoice = true
	}
	if req.CategoryID != nil {
		if *req.CategoryID == "" {
			curCategoryID = nil
		} else {
			parsed, err := uuid.Parse(*req.CategoryID)
			if err != nil {
				httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "category_id inválido")
				return
			}
			curCategoryID = &parsed
		}
	}
	if req.AmountCents != nil {
		if *req.AmountCents <= 0 {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "amount_cents deve ser maior que zero")
			return
		}
		curAmount = *req.AmountCents
	}
	if req.Description != nil && strings.TrimSpace(*req.Description) != "" {
		curDesc = strings.TrimSpace(*req.Description)
	}
	if req.OccurredAt != nil && *req.OccurredAt != "" {
		parsed, err := time.Parse("2006-01-02", *req.OccurredAt)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "occurred_at inválido")
			return
		}
		curOcc = parsed
		recomputeInvoice = true
	}
	if req.Status != nil && (*req.Status == "confirmed" || *req.Status == "pending_review") {
		curStatus = *req.Status
	}
	if req.IsReimbursement != nil {
		curReimb = *req.IsReimbursement
	}

	if recomputeInvoice {
		acc, err := h.svc.accountSvc.GetByID(ctx, userID, curAccountID)
		if err == nil && acc.Type == "credit_card" && curType != "transfer" {
			closing := int16(1)
			if acc.ClosingDay != nil {
				closing = *acc.ClosingDay
			}
			im := account.ComputeInvoiceMonth(curOcc, closing)
			curInvMonth = &im
		} else {
			curInvMonth = nil
		}
	}

	_, err = h.svc.pool.Exec(ctx, `
		UPDATE transactions
		SET account_id = $1, category_id = $2, amount_cents = $3, description = $4,
			occurred_at = $5, invoice_month = $6, status = $7, is_reimbursement = $8
		WHERE id = $9 AND user_id = $10
	`, curAccountID, curCategoryID, curAmount, curDesc, curOcc.Format("2006-01-02"), curInvMonth, curStatus, curReimb, id, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao atualizar transação")
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "status": curStatus})
}

func (h *Handler) Delete(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	id, ok := httputil.ParseUUIDParam(c, "id")
	if !ok {
		return
	}
	deleted, err := h.svc.Delete(c.Request.Context(), userID, id)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao remover transação")
		return
	}
	if !deleted {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Transação não encontrada")
		return
	}
	c.Status(http.StatusNoContent)
}

type createInstallmentReq struct {
	AccountID         string  `json:"account_id" binding:"required"`
	CategoryID        *string `json:"category_id"`
	Description       string  `json:"description" binding:"required"`
	TotalCents        int64   `json:"total_cents" binding:"required,gt=0"`
	TotalInstallments int16   `json:"total_installments" binding:"required,gte=2,lte=120"`
	FirstOccurredAt   string  `json:"first_occurred_at"`
}

func (h *Handler) CreateInstallment(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req createInstallmentReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos para parcelamento")
		return
	}
	accID, err := uuid.Parse(req.AccountID)
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "account_id inválido")
		return
	}
	var catID *uuid.UUID
	if req.CategoryID != nil && *req.CategoryID != "" {
		id, err := uuid.Parse(*req.CategoryID)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "category_id inválido")
			return
		}
		catID = &id
	}
	firstDate := time.Now().In(h.svc.loc)
	if req.FirstOccurredAt != "" {
		parsed, err := time.Parse("2006-01-02", req.FirstOccurredAt)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "first_occurred_at deve ser YYYY-MM-DD")
			return
		}
		firstDate = parsed
	}

	grp, err := h.svc.CreateInstallments(c.Request.Context(), CreateInstallmentInput{
		UserID:            userID,
		AccountID:         accID,
		CategoryID:        catID,
		Description:       req.Description,
		TotalCents:        req.TotalCents,
		TotalInstallments: req.TotalInstallments,
		FirstOccurredAt:   firstDate,
		Source:            "manual",
		Status:            "confirmed",
	})
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "CREATE_ERROR", err.Error())
		return
	}
	c.JSON(http.StatusCreated, grp)
}

func (h *Handler) ListInstallments(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	now := time.Now().In(h.svc.loc)
	currentMonth := now.Format("2006-01")

	rows, err := h.svc.pool.Query(ctx, `
		SELECT ig.id, ig.user_id, ig.account_id, a.name, ig.category_id, c.name,
			ig.description, ig.total_cents, ig.total_installments, ig.first_occurred_at, ig.created_at
		FROM installment_groups ig
		JOIN accounts a ON a.id = ig.account_id
		LEFT JOIN categories c ON c.id = ig.category_id
		WHERE ig.user_id = $1
		ORDER BY ig.created_at DESC
	`, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar parcelamentos")
		return
	}
	defer rows.Close()

	groups := make([]InstallmentGroup, 0)
	for rows.Next() {
		var g InstallmentGroup
		var firstDate time.Time
		if err := rows.Scan(
			&g.ID, &g.UserID, &g.AccountID, &g.AccountName, &g.CategoryID, &g.CategoryName,
			&g.Description, &g.TotalCents, &g.TotalInstallments, &firstDate, &g.CreatedAt,
		); err != nil {
			httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao ler parcelamentos")
			return
		}
		g.FirstOccurredAt = firstDate.Format("2006-01-02")
		g.InstallmentCents = g.TotalCents / int64(g.TotalInstallments)
		groups = append(groups, g)
	}

	for i := range groups {
		g := &groups[i]
		txRows, err := h.svc.pool.Query(ctx, `
			SELECT id, amount_cents, description, occurred_at, invoice_month, installment_number, status
			FROM transactions
			WHERE user_id = $1 AND installment_group_id = $2
			ORDER BY installment_number ASC
		`, userID, g.ID)
		if err != nil {
			continue
		}
		for txRows.Next() {
			var t Transaction
			var occ time.Time
			if err := txRows.Scan(&t.ID, &t.AmountCents, &t.Description, &occ, &t.InvoiceMonth, &t.InstallmentNumber, &t.Status); err == nil {
				t.OccurredAt = occ.Format("2006-01-02")
				g.Installments = append(g.Installments, t)
				refMonth := occ.Format("2006-01")
				if t.InvoiceMonth != nil && *t.InvoiceMonth != "" {
					refMonth = *t.InvoiceMonth
				}
				if refMonth <= currentMonth {
					g.PaidInstallments++
				} else {
					g.RemainingInstallments++
					g.RemainingCents += t.AmountCents
				}
			}
		}
		txRows.Close()
	}

	// Build 6-month invoice projection across all credit cards
	type MonthProjection struct {
		Month      string `json:"month"`
		TotalCents int64  `json:"total_cents"`
	}
	projections := make([]MonthProjection, 0, 6)
	for i := 0; i < 6; i++ {
		m := account.AddMonthsToYYYYMM(currentMonth, i)
		var total int64
		_ = h.svc.pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(CASE WHEN type = 'expense' THEN amount_cents WHEN type = 'income' THEN -amount_cents ELSE 0 END), 0)
			FROM transactions
			WHERE user_id = $1 AND invoice_month = $2
		`, userID, m).Scan(&total)
		if total < 0 {
			total = 0
		}
		projections = append(projections, MonthProjection{Month: m, TotalCents: total})
	}

	c.JSON(http.StatusOK, gin.H{
		"installments":        groups,
		"invoice_projections": projections,
	})
}

type advanceInstallmentReq struct {
	DiscountCents int64 `json:"discount_cents"`
}

func (h *Handler) AdvanceInstallment(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	groupID, ok := httputil.ParseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req advanceInstallmentReq
	_ = c.ShouldBindJSON(&req)

	ctx := c.Request.Context()
	now := time.Now().In(h.svc.loc)
	todayStr := now.Format("2006-01-02")
	currentMonth := now.Format("2006-01")

	dbTx, err := h.svc.pool.Begin(ctx)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao iniciar transação")
		return
	}
	defer dbTx.Rollback(ctx)

	var accountID uuid.UUID
	var categoryID *uuid.UUID
	var desc string
	err = dbTx.QueryRow(ctx, `
		SELECT account_id, category_id, description
		FROM installment_groups WHERE id = $1 AND user_id = $2
	`, groupID, userID).Scan(&accountID, &categoryID, &desc)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Parcelamento não encontrado")
		return
	}

	var futureSum int64
	var futureCount int
	err = dbTx.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount_cents), 0), COUNT(*)
		FROM transactions
		WHERE user_id = $1 AND installment_group_id = $2
		  AND (COALESCE(invoice_month, to_char(occurred_at, 'YYYY-MM')) > $3)
	`, userID, groupID, currentMonth).Scan(&futureSum, &futureCount)
	if err != nil || futureCount == 0 {
		httputil.WriteError(c, http.StatusBadRequest, "NO_FUTURE_INSTALLMENTS", "Não há parcelas futuras para antecipar")
		return
	}

	finalAmount := futureSum - req.DiscountCents
	if finalAmount <= 0 {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Desconto maior ou igual ao valor restante")
		return
	}

	_, err = dbTx.Exec(ctx, `
		DELETE FROM transactions
		WHERE user_id = $1 AND installment_group_id = $2
		  AND (COALESCE(invoice_month, to_char(occurred_at, 'YYYY-MM')) > $3)
	`, userID, groupID, currentMonth)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao remover parcelas futuras")
		return
	}

	acc, _ := h.svc.accountSvc.GetByID(ctx, userID, accountID)
	var invMonth *string
	if acc != nil && acc.Type == "credit_card" {
		closing := int16(1)
		if acc.ClosingDay != nil {
			closing = *acc.ClosingDay
		}
		im := account.ComputeInvoiceMonth(now, closing)
		invMonth = &im
	}

	advanceDesc := fmt.Sprintf("%s (Antecipação de %d parcelas)", desc, futureCount)
	_, err = dbTx.Exec(ctx, `
		INSERT INTO transactions (
			user_id, account_id, category_id, installment_group_id,
			type, is_reimbursement, amount_cents, description, occurred_at,
			invoice_month, source, status
		) VALUES ($1,$2,$3,$4,'expense',false,$5,$6,$7,$8,'manual','confirmed')
	`, userID, accountID, categoryID, groupID, finalAmount, advanceDesc, todayStr, invMonth)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao registrar antecipação")
		return
	}

	if err := dbTx.Commit(ctx); err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao confirmar antecipação")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"advanced_count": futureCount,
		"amount_cents":   finalAmount,
		"discount_cents": req.DiscountCents,
	})
}

func (h *Handler) DeleteInstallment(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	groupID, ok := httputil.ParseUUIDParam(c, "id")
	if !ok {
		return
	}
	futureOnly := c.Query("future_only") == "true"
	ctx := c.Request.Context()

	if futureOnly {
		currentMonth := time.Now().In(h.svc.loc).Format("2006-01")
		_, err := h.svc.pool.Exec(ctx, `
			DELETE FROM transactions
			WHERE user_id = $1 AND installment_group_id = $2
			  AND (COALESCE(invoice_month, to_char(occurred_at, 'YYYY-MM')) > $3)
		`, userID, groupID, currentMonth)
		if err != nil {
			httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao cancelar parcelas futuras")
			return
		}
		c.Status(http.StatusNoContent)
		return
	}

	tag, err := h.svc.pool.Exec(ctx, `DELETE FROM installment_groups WHERE id = $1 AND user_id = $2`, groupID, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao excluir parcelamento")
		return
	}
	if tag.RowsAffected() == 0 {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Parcelamento não encontrado")
		return
	}
	c.Status(http.StatusNoContent)
}
