package budget

import (
	"context"
	"net/http"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/account"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/recurring"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/savings"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Budget struct {
	ID            uuid.UUID `json:"id"`
	UserID        uuid.UUID `json:"user_id"`
	CategoryID    uuid.UUID `json:"category_id"`
	CategoryName  string    `json:"category_name"`
	CategorySlug  string    `json:"category_slug"`
	CategoryColor string    `json:"category_color"`
	MonthRef      string    `json:"month_ref"`
	LimitCents    int64     `json:"limit_cents"`
	SpentCents    int64     `json:"spent_cents"`
	PercentUsed   float64   `json:"percent_used"`
}

type CategoryBreakdown struct {
	CategoryID    *uuid.UUID `json:"category_id,omitempty"`
	CategoryName  string     `json:"category_name"`
	CategorySlug  string     `json:"category_slug"`
	CategoryColor string     `json:"category_color"`
	SpentCents    int64      `json:"spent_cents"`
	LimitCents    *int64     `json:"limit_cents,omitempty"`
	PercentUsed   float64    `json:"percent_used,omitempty"`
}

type MonthlyPoint struct {
	Month        string `json:"month"`
	IncomeCents  int64  `json:"income_cents"`
	ExpenseCents int64  `json:"expense_cents"`
}

type CreditCardSummary struct {
	AccountID        uuid.UUID `json:"account_id"`
	Name             string    `json:"name"`
	ClosingDay       *int16    `json:"closing_day,omitempty"`
	DueDay           *int16    `json:"due_day,omitempty"`
	OpenInvoiceMonth string    `json:"open_invoice_month"`
	OpenInvoiceCents int64     `json:"open_invoice_cents"`
	NextInvoiceMonth string    `json:"next_invoice_month"`
	NextInvoiceCents int64     `json:"next_invoice_cents"`
}

type DashboardResponse struct {
	Month                string              `json:"month"`
	LiquidBalanceCents   int64               `json:"liquid_balance_cents"`
	BenefitsBalanceCents int64               `json:"benefits_balance_cents"`
	SavingsTotalCents    int64               `json:"savings_total_cents"`
	MonthlyIncomeCents   int64               `json:"monthly_income_cents"`
	MonthlyExpenseCents  int64               `json:"monthly_expense_cents"`
	MonthlySeries        []MonthlyPoint      `json:"monthly_series"`
	CreditCards          []CreditCardSummary `json:"credit_cards"`
	ByCategory           []CategoryBreakdown `json:"by_category"`
	SavingsGoals         []savings.Goal      `json:"savings_goals"`
	PendingReviewCount   int                 `json:"pending_review_count"`
}

type Service struct {
	pool         *pgxpool.Pool
	accountSvc   *account.Service
	savingsSvc   *savings.Service
	recurringSvc *recurring.Service
	loc          *time.Location
}

func NewService(pool *pgxpool.Pool, accountSvc *account.Service, savingsSvc *savings.Service, recurringSvc *recurring.Service, loc *time.Location) *Service {
	return &Service{
		pool:         pool,
		accountSvc:   accountSvc,
		savingsSvc:   savingsSvc,
		recurringSvc: recurringSvc,
		loc:          loc,
	}
}

func (s *Service) ListBudgets(ctx context.Context, userID uuid.UUID, monthRef string) ([]Budget, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT b.id, b.user_id, b.category_id, c.name, c.slug, c.color, b.month_ref, b.limit_cents,
			GREATEST(0, COALESCE((
				SELECT SUM(CASE
					WHEN t.type = 'expense' THEN t.amount_cents
					WHEN t.type = 'income' AND t.is_reimbursement = true THEN -t.amount_cents
					ELSE 0
				END)
				FROM transactions t
				WHERE t.user_id = b.user_id AND t.category_id = b.category_id
				  AND to_char(t.occurred_at, 'YYYY-MM') = b.month_ref
			), 0)) AS spent_cents
		FROM budgets b
		JOIN categories c ON c.id = b.category_id
		WHERE b.user_id = $1 AND b.month_ref = $2
		ORDER BY c.name ASC
	`, userID, monthRef)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Budget, 0)
	for rows.Next() {
		var b Budget
		if err := rows.Scan(
			&b.ID, &b.UserID, &b.CategoryID, &b.CategoryName, &b.CategorySlug,
			&b.CategoryColor, &b.MonthRef, &b.LimitCents, &b.SpentCents,
		); err != nil {
			return nil, err
		}
		if b.LimitCents > 0 {
			b.PercentUsed = float64(b.SpentCents) * 100.0 / float64(b.LimitCents)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Service) GetDashboard(ctx context.Context, userID uuid.UUID, monthRef string) (*DashboardResponse, error) {
	// On-demand check of recurring rules for this user
	if s.recurringSvc != nil {
		_, _ = s.recurringSvc.ProcessDueRules(ctx, &userID)
	}

	accs, err := s.accountSvc.ListWithBalances(ctx, userID, false)
	if err != nil {
		return nil, err
	}

	var liquidCents, benefitsCents int64
	creditCards := make([]CreditCardSummary, 0)
	for _, a := range accs {
		switch a.Type {
		case "checking", "wallet":
			liquidCents += a.CurrentBalanceCents
		case "benefit_card":
			benefitsCents += a.CurrentBalanceCents
		case "credit_card":
			creditCards = append(creditCards, CreditCardSummary{
				AccountID:        a.ID,
				Name:             a.Name,
				ClosingDay:       a.ClosingDay,
				DueDay:           a.DueDay,
				OpenInvoiceMonth: a.OpenInvoiceMonth,
				OpenInvoiceCents: a.OpenInvoiceCents,
				NextInvoiceMonth: a.NextInvoiceMonth,
				NextInvoiceCents: a.NextInvoiceCents,
			})
		}
	}

	goals, err := s.savingsSvc.List(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	var savingsTotal int64
	for _, g := range goals {
		savingsTotal += g.CurrentCents
	}

	// Monthly income (excluding reimbursements) & net monthly expense (expenses minus reimbursements)
	var monthlyIncome, monthlyExpense int64
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN type = 'income' AND is_reimbursement = false THEN amount_cents ELSE 0 END), 0),
			GREATEST(0, COALESCE(SUM(CASE
				WHEN type = 'expense' THEN amount_cents
				WHEN type = 'income' AND is_reimbursement = true THEN -amount_cents
				ELSE 0
			END), 0))
		FROM transactions
		WHERE user_id = $1 AND to_char(occurred_at, 'YYYY-MM') = $2
	`, userID, monthRef).Scan(&monthlyIncome, &monthlyExpense)

	// 6-month series ending at monthRef
	series := make([]MonthlyPoint, 0, 6)
	for i := -5; i <= 0; i++ {
		m := account.AddMonthsToYYYYMM(monthRef, i)
		var inc, exp int64
		_ = s.pool.QueryRow(ctx, `
			SELECT
				COALESCE(SUM(CASE WHEN type = 'income' AND is_reimbursement = false THEN amount_cents ELSE 0 END), 0),
				GREATEST(0, COALESCE(SUM(CASE
					WHEN type = 'expense' THEN amount_cents
					WHEN type = 'income' AND is_reimbursement = true THEN -amount_cents
					ELSE 0
				END), 0))
			FROM transactions
			WHERE user_id = $1 AND to_char(occurred_at, 'YYYY-MM') = $2
		`, userID, m).Scan(&inc, &exp)
		series = append(series, MonthlyPoint{
			Month:        m,
			IncomeCents:  inc,
			ExpenseCents: exp,
		})
	}

	// Category breakdown with budget limits
	byCategory := make([]CategoryBreakdown, 0)
	rows, err := s.pool.Query(ctx, `
		WITH spent AS (
			SELECT
				t.category_id,
				GREATEST(0, SUM(CASE
					WHEN t.type = 'expense' THEN t.amount_cents
					WHEN t.type = 'income' AND t.is_reimbursement = true THEN -t.amount_cents
					ELSE 0
				END)) AS spent_cents
			FROM transactions t
			WHERE t.user_id = $1 AND to_char(t.occurred_at, 'YYYY-MM') = $2
			  AND (t.type = 'expense' OR (t.type = 'income' AND t.is_reimbursement = true))
			GROUP BY t.category_id
		)
		SELECT
			COALESCE(s.category_id, b.category_id) AS cat_id,
			COALESCE(c.name, 'Sem categoria') AS cat_name,
			COALESCE(c.slug, 'sem-categoria') AS cat_slug,
			COALESCE(c.color, '#64748b') AS cat_color,
			COALESCE(s.spent_cents, 0) AS spent_cents,
			b.limit_cents
		FROM spent s
		FULL OUTER JOIN budgets b
			ON b.category_id = s.category_id AND b.user_id = $1 AND b.month_ref = $2
		LEFT JOIN categories c ON c.id = COALESCE(s.category_id, b.category_id)
		WHERE COALESCE(s.spent_cents, 0) > 0 OR b.limit_cents IS NOT NULL
		ORDER BY COALESCE(s.spent_cents, 0) DESC
	`, userID, monthRef)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var cb CategoryBreakdown
			if err := rows.Scan(&cb.CategoryID, &cb.CategoryName, &cb.CategorySlug, &cb.CategoryColor, &cb.SpentCents, &cb.LimitCents); err == nil {
				if cb.LimitCents != nil && *cb.LimitCents > 0 {
					cb.PercentUsed = float64(cb.SpentCents) * 100.0 / float64(*cb.LimitCents)
				}
				byCategory = append(byCategory, cb)
			}
		}
	}

	var pendingCount int
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM transactions WHERE user_id = $1 AND status = 'pending_review'
	`, userID).Scan(&pendingCount)

	return &DashboardResponse{
		Month:                monthRef,
		LiquidBalanceCents:   liquidCents,
		BenefitsBalanceCents: benefitsCents,
		SavingsTotalCents:    savingsTotal,
		MonthlyIncomeCents:   monthlyIncome,
		MonthlyExpenseCents:  monthlyExpense,
		MonthlySeries:        series,
		CreditCards:          creditCards,
		ByCategory:           byCategory,
		SavingsGoals:         goals,
		PendingReviewCount:   pendingCount,
	}, nil
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Dashboard(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	month := c.Query("month")
	if len(month) != 7 {
		month = time.Now().In(h.svc.loc).Format("2006-01")
	}
	res, err := h.svc.GetDashboard(c.Request.Context(), userID, month)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao carregar dashboard")
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handler) List(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	month := c.Query("month")
	if len(month) != 7 {
		month = time.Now().In(h.svc.loc).Format("2006-01")
	}
	budgets, err := h.svc.ListBudgets(c.Request.Context(), userID, month)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar orçamentos")
		return
	}
	c.JSON(http.StatusOK, gin.H{"month": month, "budgets": budgets})
}

type upsertBudgetReq struct {
	CategoryID string `json:"category_id" binding:"required"`
	MonthRef   string `json:"month_ref" binding:"required"`
	LimitCents int64  `json:"limit_cents" binding:"required,gt=0"`
}

func (h *Handler) Upsert(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req upsertBudgetReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos para orçamento")
		return
	}
	if len(req.MonthRef) != 7 {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "month_ref deve ser YYYY-MM")
		return
	}
	catID, err := uuid.Parse(req.CategoryID)
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "category_id inválido")
		return
	}

	var id uuid.UUID
	err = h.svc.pool.QueryRow(c.Request.Context(), `
		INSERT INTO budgets (user_id, category_id, month_ref, limit_cents)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, category_id, month_ref)
		DO UPDATE SET limit_cents = EXCLUDED.limit_cents
		RETURNING id
	`, userID, catID, req.MonthRef, req.LimitCents).Scan(&id)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao salvar orçamento")
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "category_id": catID, "month_ref": req.MonthRef, "limit_cents": req.LimitCents})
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
	tag, err := h.svc.pool.Exec(c.Request.Context(), `DELETE FROM budgets WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao remover orçamento")
		return
	}
	if tag.RowsAffected() == 0 {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Orçamento não encontrado")
		return
	}
	c.Status(http.StatusNoContent)
}
