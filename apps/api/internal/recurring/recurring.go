package recurring

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/transaction"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Rule struct {
	ID           uuid.UUID  `json:"id"`
	UserID       uuid.UUID  `json:"user_id"`
	AccountID    uuid.UUID  `json:"account_id"`
	AccountName  string     `json:"account_name,omitempty"`
	CategoryID   *uuid.UUID `json:"category_id,omitempty"`
	CategoryName *string    `json:"category_name,omitempty"`
	Type         string     `json:"type"`
	Description  string     `json:"description"`
	AmountCents  int64      `json:"amount_cents"`
	ScheduleType string     `json:"schedule_type"`
	DayOfMonth   *int16     `json:"day_of_month,omitempty"`
	NextRunDate  string     `json:"next_run_date"`
	AutoConfirm  bool       `json:"auto_confirm"`
	IsActive     bool       `json:"is_active"`
	CreatedAt    time.Time  `json:"created_at"`
}

type Service struct {
	pool  *pgxpool.Pool
	txSvc *transaction.Service
	loc   *time.Location
}

func NewService(pool *pgxpool.Pool, txSvc *transaction.Service, loc *time.Location) *Service {
	return &Service{pool: pool, txSvc: txSvc, loc: loc}
}

// EasterSunday returns Easter Sunday for the given year (Anonymous Gregorian algorithm).
func EasterSunday(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// IsBrazilianNationalHoliday checks fixed + movable Brazilian national holidays.
func IsBrazilianNationalHoliday(d time.Time) bool {
	year, month, day := d.Date()
	// Fixed national holidays
	fixed := [][2]int{
		{1, 1},   // Confraternização Universal
		{4, 21},  // Tiradentes
		{5, 1},   // Dia do Trabalho
		{9, 7},   // Independência do Brasil
		{10, 12}, // Nossa Senhora Aparecida
		{11, 2},  // Finados
		{11, 15}, // Proclamação da República
		{11, 20}, // Dia Nacional de Zumbi e da Consciência Negra
		{12, 25}, // Natal
	}
	for _, f := range fixed {
		if int(month) == f[0] && day == f[1] {
			return true
		}
	}

	// Movable holidays based on Easter
	easter := EasterSunday(year)
	movable := []time.Time{
		easter.AddDate(0, 0, -48), // Segunda de Carnaval
		easter.AddDate(0, 0, -47), // Terça de Carnaval
		easter.AddDate(0, 0, -2),  // Sexta-feira Santa
		easter.AddDate(0, 0, 60),  // Corpus Christi
	}
	for _, m := range movable {
		if m.Month() == month && m.Day() == day {
			return true
		}
	}
	return false
}

func IsBusinessDay(d time.Time) bool {
	wd := d.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	return !IsBrazilianNationalHoliday(d)
}

// FifthBusinessDay calculates the 5th business day of the given year/month in Brazil.
func FifthBusinessDay(year int, month time.Month) time.Time {
	count := 0
	for day := 1; day <= 31; day++ {
		d := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		if d.Month() != month {
			break
		}
		if IsBusinessDay(d) {
			count++
			if count == 5 {
				return d
			}
		}
	}
	return time.Date(year, month, 5, 0, 0, 0, 0, time.UTC)
}

// ComputeNextRunDate computes the next scheduled date >= fromDate (or strictly > if exclusive).
func ComputeNextRunDate(scheduleType string, dayOfMonth *int16, fromDate time.Time, after bool) time.Time {
	y, m, _ := fromDate.Date()
	for offset := 0; offset <= 2; offset++ {
		target := time.Date(y, m+time.Month(offset), 1, 0, 0, 0, 0, time.UTC)
		var candidate time.Time
		if scheduleType == "fifth_business_day" {
			candidate = FifthBusinessDay(target.Year(), target.Month())
		} else {
			dom := 1
			if dayOfMonth != nil && *dayOfMonth >= 1 && *dayOfMonth <= 31 {
				dom = int(*dayOfMonth)
			}
			lastDay := time.Date(target.Year(), target.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
			if dom > lastDay {
				dom = lastDay
			}
			candidate = time.Date(target.Year(), target.Month(), dom, 0, 0, 0, 0, time.UTC)
		}
		if after {
			if candidate.After(fromDate) {
				return candidate
			}
		} else {
			if !candidate.Before(fromDate) {
				return candidate
			}
		}
	}
	return fromDate.AddDate(0, 1, 0)
}

// ProcessDueRules runs all active rules whose next_run_date <= today (America/Sao_Paulo).
// If userID is non-nil, only processes rules for that user.
func (s *Service) ProcessDueRules(ctx context.Context, userID *uuid.UUID) (int, error) {
	now := time.Now().In(s.loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	todayStr := today.Format("2006-01-02")

	query := `
		SELECT id, user_id, account_id, category_id, type, description, amount_cents, schedule_type, day_of_month, next_run_date, auto_confirm
		FROM recurring_rules
		WHERE is_active = true AND next_run_date <= $1::date
	`
	args := []any{todayStr}
	if userID != nil {
		query += ` AND user_id = $2`
		args = append(args, *userID)
	}

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	type dueRule struct {
		id           uuid.UUID
		userID       uuid.UUID
		accountID    uuid.UUID
		categoryID   *uuid.UUID
		txType       string
		description  string
		amountCents  int64
		scheduleType string
		dayOfMonth   *int16
		nextRunDate  time.Time
		autoConfirm  bool
	}
	var due []dueRule
	for rows.Next() {
		var r dueRule
		if err := rows.Scan(
			&r.id, &r.userID, &r.accountID, &r.categoryID, &r.txType,
			&r.description, &r.amountCents, &r.scheduleType, &r.dayOfMonth, &r.nextRunDate, &r.autoConfirm,
		); err != nil {
			return 0, err
		}
		due = append(due, r)
	}

	created := 0
	for _, r := range due {
		runDate := r.nextRunDate
		// Guard against runaway catch-up (max 12 months at once)
		for iter := 0; iter < 12 && !runDate.After(today); iter++ {
			status := "confirmed"
			if !r.autoConfirm {
				status = "pending_review"
			}
			extHash := "rec:" + r.id.String() + ":" + runDate.Format("2006-01-02")
			tx, err := s.txSvc.Create(ctx, transaction.CreateInput{
				UserID:       r.userID,
				AccountID:    r.accountID,
				CategoryID:   r.categoryID,
				Type:         r.txType,
				AmountCents:  r.amountCents,
				Description:  r.description,
				OccurredAt:   runDate,
				Source:       "recurring",
				Status:       status,
				ExternalHash: &extHash,
			})
			if err == nil && tx != nil {
				_, _ = s.pool.Exec(ctx, `UPDATE transactions SET recurring_rule_id = $1 WHERE id = $2`, r.id, tx.ID)
				created++
			}
			runDate = ComputeNextRunDate(r.scheduleType, r.dayOfMonth, runDate, true)
		}
		_, _ = s.pool.Exec(ctx, `UPDATE recurring_rules SET next_run_date = $1 WHERE id = $2`, runDate.Format("2006-01-02"), r.id)
	}
	return created, nil
}

// StartTicker runs ProcessDueRules on startup and every 6 hours.
func (s *Service) StartTicker(ctx context.Context) {
	go func() {
		if n, err := s.ProcessDueRules(ctx, nil); err != nil {
			log.Printf("recurring startup check error: %v", err)
		} else if n > 0 {
			log.Printf("recurring startup created %d transactions", n)
		}

		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if n, err := s.ProcessDueRules(ctx, nil); err != nil {
					log.Printf("recurring ticker error: %v", err)
				} else if n > 0 {
					log.Printf("recurring ticker created %d transactions", n)
				}
			}
		}
	}()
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
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT r.id, r.user_id, r.account_id, a.name, r.category_id, c.name,
			r.type, r.description, r.amount_cents, r.schedule_type, r.day_of_month,
			r.next_run_date, r.auto_confirm, r.is_active, r.created_at
		FROM recurring_rules r
		JOIN accounts a ON a.id = r.account_id
		LEFT JOIN categories c ON c.id = r.category_id
		WHERE r.user_id = $1
		ORDER BY r.is_active DESC, r.type DESC, r.next_run_date ASC
	`, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar recorrências")
		return
	}
	defer rows.Close()

	rules := make([]Rule, 0)
	for rows.Next() {
		var r Rule
		var nextRun time.Time
		if err := rows.Scan(
			&r.ID, &r.UserID, &r.AccountID, &r.AccountName, &r.CategoryID, &r.CategoryName,
			&r.Type, &r.Description, &r.AmountCents, &r.ScheduleType, &r.DayOfMonth,
			&nextRun, &r.AutoConfirm, &r.IsActive, &r.CreatedAt,
		); err != nil {
			httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao ler recorrências")
			return
		}
		r.NextRunDate = nextRun.Format("2006-01-02")
		rules = append(rules, r)
	}
	c.JSON(http.StatusOK, gin.H{"recurring_rules": rules})
}

type createRuleReq struct {
	AccountID    string  `json:"account_id" binding:"required"`
	CategoryID   *string `json:"category_id"`
	Type         string  `json:"type" binding:"required"`
	Description  string  `json:"description" binding:"required"`
	AmountCents  int64   `json:"amount_cents" binding:"required,gt=0"`
	ScheduleType string  `json:"schedule_type" binding:"required"`
	DayOfMonth   *int16  `json:"day_of_month"`
	NextRunDate  string  `json:"next_run_date"`
	AutoConfirm  *bool   `json:"auto_confirm"`
}

func (h *Handler) Create(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req createRuleReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos para regra recorrente")
		return
	}
	if req.Type != "income" && req.Type != "expense" {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Tipo deve ser income ou expense")
		return
	}
	if req.ScheduleType != "day_of_month" && req.ScheduleType != "fifth_business_day" {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "schedule_type inválido")
		return
	}
	if req.ScheduleType == "day_of_month" && (req.DayOfMonth == nil || *req.DayOfMonth < 1 || *req.DayOfMonth > 31) {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "day_of_month deve estar entre 1 e 31")
		return
	}
	accID, err := uuid.Parse(req.AccountID)
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "account_id inválido")
		return
	}
	var catID *uuid.UUID
	if req.CategoryID != nil && *req.CategoryID != "" {
		parsed, err := uuid.Parse(*req.CategoryID)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "category_id inválido")
			return
		}
		catID = &parsed
	}

	now := time.Now().In(h.svc.loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	nextRun := ComputeNextRunDate(req.ScheduleType, req.DayOfMonth, today, false)
	if req.NextRunDate != "" {
		if parsed, err := time.Parse("2006-01-02", req.NextRunDate); err == nil {
			nextRun = parsed
		}
	}

	autoConfirm := true
	if req.AutoConfirm != nil {
		autoConfirm = *req.AutoConfirm
	}

	var r Rule
	var nr time.Time
	err = h.svc.pool.QueryRow(c.Request.Context(), `
		INSERT INTO recurring_rules (
			user_id, account_id, category_id, type, description,
			amount_cents, schedule_type, day_of_month, next_run_date, auto_confirm
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id, user_id, account_id, category_id, type, description,
			amount_cents, schedule_type, day_of_month, next_run_date, auto_confirm, is_active, created_at
	`, userID, accID, catID, req.Type, strings.TrimSpace(req.Description),
		req.AmountCents, req.ScheduleType, req.DayOfMonth, nextRun.Format("2006-01-02"), autoConfirm,
	).Scan(
		&r.ID, &r.UserID, &r.AccountID, &r.CategoryID, &r.Type, &r.Description,
		&r.AmountCents, &r.ScheduleType, &r.DayOfMonth, &nr, &r.AutoConfirm, &r.IsActive, &r.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao criar regra recorrente")
		return
	}
	r.NextRunDate = nr.Format("2006-01-02")
	c.JSON(http.StatusCreated, r)
}

type updateRuleReq struct {
	Description  *string `json:"description"`
	AmountCents  *int64  `json:"amount_cents"`
	ScheduleType *string `json:"schedule_type"`
	DayOfMonth   *int16  `json:"day_of_month"`
	AutoConfirm  *bool   `json:"auto_confirm"`
	IsActive     *bool   `json:"is_active"`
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
	var req updateRuleReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos")
		return
	}

	var r Rule
	var nr time.Time
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		SELECT id, user_id, account_id, category_id, type, description, amount_cents,
			schedule_type, day_of_month, next_run_date, auto_confirm, is_active, created_at
		FROM recurring_rules WHERE id = $1 AND user_id = $2
	`, id, userID).Scan(
		&r.ID, &r.UserID, &r.AccountID, &r.CategoryID, &r.Type, &r.Description, &r.AmountCents,
		&r.ScheduleType, &r.DayOfMonth, &nr, &r.AutoConfirm, &r.IsActive, &r.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Regra não encontrada")
		return
	}

	if req.Description != nil && strings.TrimSpace(*req.Description) != "" {
		r.Description = strings.TrimSpace(*req.Description)
	}
	if req.AmountCents != nil && *req.AmountCents > 0 {
		r.AmountCents = *req.AmountCents
	}
	scheduleChanged := false
	if req.ScheduleType != nil && (*req.ScheduleType == "day_of_month" || *req.ScheduleType == "fifth_business_day") {
		r.ScheduleType = *req.ScheduleType
		scheduleChanged = true
	}
	if req.DayOfMonth != nil {
		r.DayOfMonth = req.DayOfMonth
		scheduleChanged = true
	}
	if req.AutoConfirm != nil {
		r.AutoConfirm = *req.AutoConfirm
	}
	if req.IsActive != nil {
		r.IsActive = *req.IsActive
	}
	if scheduleChanged {
		now := time.Now().In(h.svc.loc)
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		nr = ComputeNextRunDate(r.ScheduleType, r.DayOfMonth, today, false)
	}

	_, err = h.svc.pool.Exec(c.Request.Context(), `
		UPDATE recurring_rules
		SET description = $1, amount_cents = $2, schedule_type = $3, day_of_month = $4,
			next_run_date = $5, auto_confirm = $6, is_active = $7
		WHERE id = $8 AND user_id = $9
	`, r.Description, r.AmountCents, r.ScheduleType, r.DayOfMonth, nr.Format("2006-01-02"), r.AutoConfirm, r.IsActive, id, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao atualizar regra")
		return
	}
	r.NextRunDate = nr.Format("2006-01-02")
	c.JSON(http.StatusOK, r)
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
	tag, err := h.svc.pool.Exec(c.Request.Context(), `DELETE FROM recurring_rules WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao remover regra")
		return
	}
	if tag.RowsAffected() == 0 {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Regra não encontrada")
		return
	}
	c.Status(http.StatusNoContent)
}
