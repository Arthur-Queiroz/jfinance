package savings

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

type Goal struct {
	ID              uuid.UUID `json:"id"`
	UserID          uuid.UUID `json:"user_id"`
	Name            string    `json:"name"`
	Institution     *string   `json:"institution,omitempty"`
	TargetCents     *int64    `json:"target_cents,omitempty"`
	CurrentCents    int64     `json:"current_cents"`
	TargetDate      *string   `json:"target_date,omitempty"`
	Aliases         []string  `json:"aliases"`
	IsArchived      bool      `json:"is_archived"`
	ProgressPercent float64   `json:"progress_percent"`
	CreatedAt       time.Time `json:"created_at"`
}

type Movement struct {
	ID            uuid.UUID  `json:"id"`
	UserID        uuid.UUID  `json:"user_id"`
	GoalID        uuid.UUID  `json:"goal_id"`
	AccountID     *uuid.UUID `json:"account_id,omitempty"`
	AccountName   *string    `json:"account_name,omitempty"`
	TransactionID *uuid.UUID `json:"transaction_id,omitempty"`
	Type          string     `json:"type"`
	AmountCents   int64      `json:"amount_cents"`
	Description   string     `json:"description"`
	OccurredAt    string     `json:"occurred_at"`
	Source        string     `json:"source"`
	CreatedAt     time.Time  `json:"created_at"`
}

type Service struct {
	pool *pgxpool.Pool
	loc  *time.Location
}

func NewService(pool *pgxpool.Pool, loc *time.Location) *Service {
	return &Service{pool: pool, loc: loc}
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, includeArchived bool) ([]Goal, error) {
	query := `
		SELECT id, user_id, name, institution, target_cents, current_cents, target_date, aliases, is_archived, created_at
		FROM savings_goals
		WHERE user_id = $1
	`
	if !includeArchived {
		query += ` AND is_archived = false`
	}
	query += ` ORDER BY created_at ASC`

	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Goal, 0)
	for rows.Next() {
		var g Goal
		var td *time.Time
		if err := rows.Scan(
			&g.ID, &g.UserID, &g.Name, &g.Institution, &g.TargetCents,
			&g.CurrentCents, &td, &g.Aliases, &g.IsArchived, &g.CreatedAt,
		); err != nil {
			return nil, err
		}
		if td != nil {
			s := td.Format("2006-01-02")
			g.TargetDate = &s
		}
		if g.Aliases == nil {
			g.Aliases = []string{}
		}
		if g.TargetCents != nil && *g.TargetCents > 0 {
			g.ProgressPercent = float64(g.CurrentCents) * 100.0 / float64(*g.TargetCents)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Service) ResolveByNameOrAlias(ctx context.Context, userID uuid.UUID, query string) (*Goal, error) {
	goals, err := s.List(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	q := category.NormalizeText(query)
	for i := range goals {
		g := &goals[i]
		if category.NormalizeText(g.Name) == q {
			return g, nil
		}
		for _, a := range g.Aliases {
			if category.NormalizeText(a) == q {
				return g, nil
			}
		}
	}
	for i := range goals {
		g := &goals[i]
		if strings.Contains(category.NormalizeText(g.Name), q) || strings.Contains(q, category.NormalizeText(g.Name)) {
			return g, nil
		}
		for _, a := range g.Aliases {
			na := category.NormalizeText(a)
			if na != "" && (strings.Contains(na, q) || strings.Contains(q, na)) {
				return g, nil
			}
		}
	}
	return nil, nil
}

type MovementInput struct {
	UserID      uuid.UUID
	GoalID      uuid.UUID
	AccountID   *uuid.UUID
	Type        string // deposit, withdraw, yield
	AmountCents int64
	Description string
	OccurredAt  time.Time
	Source      string
}

func (s *Service) AddMovement(ctx context.Context, in MovementInput) (*Movement, *Goal, error) {
	if in.AmountCents <= 0 {
		return nil, nil, fmt.Errorf("amount_cents must be positive")
	}
	if in.Type != "deposit" && in.Type != "withdraw" && in.Type != "yield" {
		return nil, nil, fmt.Errorf("invalid movement type")
	}
	if in.Source == "" {
		in.Source = "manual"
	}

	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer dbTx.Rollback(ctx)

	var goal Goal
	var td *time.Time
	err = dbTx.QueryRow(ctx, `
		SELECT id, user_id, name, institution, target_cents, current_cents, target_date, aliases, is_archived, created_at
		FROM savings_goals WHERE id = $1 AND user_id = $2 FOR UPDATE
	`, in.GoalID, in.UserID).Scan(
		&goal.ID, &goal.UserID, &goal.Name, &goal.Institution, &goal.TargetCents,
		&goal.CurrentCents, &td, &goal.Aliases, &goal.IsArchived, &goal.CreatedAt,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("caixinha não encontrada")
	}

	newBalance := goal.CurrentCents
	if in.Type == "deposit" || in.Type == "yield" {
		newBalance += in.AmountCents
	} else {
		if in.AmountCents > goal.CurrentCents {
			return nil, nil, fmt.Errorf("saldo insuficiente na caixinha")
		}
		newBalance -= in.AmountCents
	}

	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		switch in.Type {
		case "deposit":
			desc = "Aporte em " + goal.Name
		case "withdraw":
			desc = "Resgate de " + goal.Name
		case "yield":
			desc = "Rendimento — " + goal.Name
		}
	}

	// If linked to an account on deposit/withdraw, create a 'transfer' transaction so checking balance updates
	// without counting as monthly expense or income (Invariant Rule #3).
	var linkedTxID *uuid.UUID
	if in.AccountID != nil && (in.Type == "deposit" || in.Type == "withdraw") {
		var txID uuid.UUID
		if in.Type == "deposit" {
			// Money leaves checking account -> transfer out (account_id = checking, transfer_account_id = NULL)
			err = dbTx.QueryRow(ctx, `
				INSERT INTO transactions (user_id, account_id, type, amount_cents, description, occurred_at, source, status)
				VALUES ($1, $2, 'transfer', $3, $4, $5, $6, 'confirmed')
				RETURNING id
			`, in.UserID, *in.AccountID, in.AmountCents, desc, in.OccurredAt.Format("2006-01-02"), in.Source).Scan(&txID)
		} else {
			// Money returns to checking account -> transfer in (account_id = checking, transfer_account_id = checking? No: use transfer_account_id = checking with account_id = checking would net 0. Let's check accountBalance logic!)
			// Wait: in accountBalance: account_id = X & type='transfer' => -amount; transfer_account_id = X & type='transfer' => +amount.
			// So for withdraw back to account X, we record account_id = X, transfer_account_id = NULL? No, that would subtract!
			// Let's handle savings withdraw cleanly: we store type='transfer', account_id = *in.AccountID, transfer_account_id = *in.AccountID? That nets 0!
			// Instead, for withdraw from savings into checking, let's insert with metadata {"savings_withdraw": true} and in accountBalance OR simply:
			// Actually, if we want checking balance to increase without inflating monthly income, we can insert type='income', is_reimbursement=true OR even better, let's check:
			// On deposit: account_id = checking, transfer_account_id = NULL => accountBalance subtracts amount_cents (because account_id = X AND type = 'transfer' => -amount).
			// On withdraw: we want accountBalance to ADD amount_cents while type = 'transfer'. Since account_id is NOT NULL in schema, let's support metadata->>'direction' = 'in' in accountBalance, OR even cleaner: we can update accountBalance query!
			err = dbTx.QueryRow(ctx, `
				INSERT INTO transactions (user_id, account_id, transfer_account_id, type, amount_cents, description, occurred_at, source, status, metadata)
				VALUES ($1, $2, $2, 'transfer', $3, $4, $5, $6, 'confirmed', '{"savings_direction":"in"}'::jsonb)
				RETURNING id
			`, in.UserID, *in.AccountID, in.AmountCents, desc, in.OccurredAt.Format("2006-01-02"), in.Source).Scan(&txID)
		}
		if err != nil {
			return nil, nil, err
		}
		linkedTxID = &txID
	}

	_, err = dbTx.Exec(ctx, `UPDATE savings_goals SET current_cents = $1 WHERE id = $2`, newBalance, goal.ID)
	if err != nil {
		return nil, nil, err
	}
	goal.CurrentCents = newBalance
	if td != nil {
		s := td.Format("2006-01-02")
		goal.TargetDate = &s
	}
	if goal.TargetCents != nil && *goal.TargetCents > 0 {
		goal.ProgressPercent = float64(goal.CurrentCents) * 100.0 / float64(*goal.TargetCents)
	}

	var mv Movement
	var occ time.Time
	err = dbTx.QueryRow(ctx, `
		INSERT INTO savings_movements (user_id, goal_id, account_id, transaction_id, type, amount_cents, description, occurred_at, source)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, user_id, goal_id, account_id, transaction_id, type, amount_cents, description, occurred_at, source, created_at
	`, in.UserID, goal.ID, in.AccountID, linkedTxID, in.Type, in.AmountCents, desc, in.OccurredAt.Format("2006-01-02"), in.Source).Scan(
		&mv.ID, &mv.UserID, &mv.GoalID, &mv.AccountID, &mv.TransactionID,
		&mv.Type, &mv.AmountCents, &mv.Description, &occ, &mv.Source, &mv.CreatedAt,
	)
	if err != nil {
		return nil, nil, err
	}
	mv.OccurredAt = occ.Format("2006-01-02")

	if err := dbTx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return &mv, &goal, nil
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
	goals, err := h.svc.List(c.Request.Context(), userID, c.Query("include_archived") == "true")
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar caixinhas")
		return
	}
	var total int64
	for _, g := range goals {
		if !g.IsArchived {
			total += g.CurrentCents
		}
	}
	c.JSON(http.StatusOK, gin.H{"savings_goals": goals, "total_cents": total})
}

type createGoalReq struct {
	Name         string   `json:"name" binding:"required"`
	Institution  *string  `json:"institution"`
	TargetCents  *int64   `json:"target_cents"`
	CurrentCents int64    `json:"current_cents"`
	TargetDate   *string  `json:"target_date"`
	Aliases      []string `json:"aliases"`
}

func (h *Handler) Create(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req createGoalReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Nome da caixinha é obrigatório")
		return
	}
	if req.TargetCents != nil && *req.TargetCents <= 0 {
		req.TargetCents = nil
	}
	var targetDate *string
	if req.TargetDate != nil && strings.TrimSpace(*req.TargetDate) != "" {
		if _, err := time.Parse("2006-01-02", *req.TargetDate); err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "target_date deve ser YYYY-MM-DD")
			return
		}
		targetDate = req.TargetDate
	}
	aliases := req.Aliases
	if aliases == nil {
		aliases = []string{}
	}

	var g Goal
	var td *time.Time
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		INSERT INTO savings_goals (user_id, name, institution, target_cents, current_cents, target_date, aliases)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, user_id, name, institution, target_cents, current_cents, target_date, aliases, is_archived, created_at
	`, userID, strings.TrimSpace(req.Name), req.Institution, req.TargetCents, req.CurrentCents, targetDate, aliases).Scan(
		&g.ID, &g.UserID, &g.Name, &g.Institution, &g.TargetCents,
		&g.CurrentCents, &td, &g.Aliases, &g.IsArchived, &g.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao criar caixinha")
		return
	}
	if td != nil {
		s := td.Format("2006-01-02")
		g.TargetDate = &s
	}
	if g.TargetCents != nil && *g.TargetCents > 0 {
		g.ProgressPercent = float64(g.CurrentCents) * 100.0 / float64(*g.TargetCents)
	}
	c.JSON(http.StatusCreated, g)
}

type updateGoalReq struct {
	Name        *string   `json:"name"`
	Institution *string   `json:"institution"`
	TargetCents *int64    `json:"target_cents"`
	TargetDate  *string   `json:"target_date"`
	Aliases     *[]string `json:"aliases"`
	IsArchived  *bool     `json:"is_archived"`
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
	var req updateGoalReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos")
		return
	}

	var g Goal
	var td *time.Time
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		SELECT id, user_id, name, institution, target_cents, current_cents, target_date, aliases, is_archived, created_at
		FROM savings_goals WHERE id = $1 AND user_id = $2
	`, id, userID).Scan(
		&g.ID, &g.UserID, &g.Name, &g.Institution, &g.TargetCents,
		&g.CurrentCents, &td, &g.Aliases, &g.IsArchived, &g.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Caixinha não encontrada")
		return
	}
	var tdStr *string
	if td != nil {
		s := td.Format("2006-01-02")
		tdStr = &s
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		g.Name = strings.TrimSpace(*req.Name)
	}
	if req.Institution != nil {
		g.Institution = req.Institution
	}
	if req.TargetCents != nil {
		if *req.TargetCents <= 0 {
			g.TargetCents = nil
		} else {
			g.TargetCents = req.TargetCents
		}
	}
	if req.TargetDate != nil {
		if *req.TargetDate == "" {
			tdStr = nil
		} else {
			tdStr = req.TargetDate
		}
	}
	if req.Aliases != nil {
		g.Aliases = *req.Aliases
	}
	if req.IsArchived != nil {
		g.IsArchived = *req.IsArchived
	}

	_, err = h.svc.pool.Exec(c.Request.Context(), `
		UPDATE savings_goals
		SET name = $1, institution = $2, target_cents = $3, target_date = $4, aliases = $5, is_archived = $6
		WHERE id = $7 AND user_id = $8
	`, g.Name, g.Institution, g.TargetCents, tdStr, g.Aliases, g.IsArchived, id, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao atualizar caixinha")
		return
	}
	g.TargetDate = tdStr
	if g.TargetCents != nil && *g.TargetCents > 0 {
		g.ProgressPercent = float64(g.CurrentCents) * 100.0 / float64(*g.TargetCents)
	}
	c.JSON(http.StatusOK, g)
}

type addMovementReq struct {
	AccountID   *string `json:"account_id"`
	Type        string  `json:"type" binding:"required"`
	AmountCents int64   `json:"amount_cents" binding:"required,gt=0"`
	Description string  `json:"description"`
	OccurredAt  string  `json:"occurred_at"`
}

func (h *Handler) AddMovement(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	goalID, ok := httputil.ParseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req addMovementReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos para movimentação")
		return
	}
	var accID *uuid.UUID
	if req.AccountID != nil && *req.AccountID != "" {
		parsed, err := uuid.Parse(*req.AccountID)
		if err != nil {
			httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "account_id inválido")
			return
		}
		accID = &parsed
	}
	occ := time.Now().In(h.svc.loc)
	if req.OccurredAt != "" {
		if parsed, err := time.Parse("2006-01-02", req.OccurredAt); err == nil {
			occ = parsed
		}
	}

	mv, goal, err := h.svc.AddMovement(c.Request.Context(), MovementInput{
		UserID:      userID,
		GoalID:      goalID,
		AccountID:   accID,
		Type:        req.Type,
		AmountCents: req.AmountCents,
		Description: req.Description,
		OccurredAt:  occ,
		Source:      "manual",
	})
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "MOVEMENT_ERROR", err.Error())
		return
	}
	c.JSON(http.StatusCreated, gin.H{"movement": mv, "goal": goal})
}

func (h *Handler) ListMovements(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	goalID, ok := httputil.ParseUUIDParam(c, "id")
	if !ok {
		return
	}
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT m.id, m.user_id, m.goal_id, m.account_id, a.name, m.transaction_id,
			m.type, m.amount_cents, m.description, m.occurred_at, m.source, m.created_at
		FROM savings_movements m
		LEFT JOIN accounts a ON a.id = m.account_id
		WHERE m.user_id = $1 AND m.goal_id = $2
		ORDER BY m.occurred_at DESC, m.created_at DESC
		LIMIT 100
	`, userID, goalID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar movimentações")
		return
	}
	defer rows.Close()

	out := make([]Movement, 0)
	for rows.Next() {
		var mv Movement
		var occ time.Time
		if err := rows.Scan(
			&mv.ID, &mv.UserID, &mv.GoalID, &mv.AccountID, &mv.AccountName, &mv.TransactionID,
			&mv.Type, &mv.AmountCents, &mv.Description, &occ, &mv.Source, &mv.CreatedAt,
		); err != nil {
			httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao ler movimentações")
			return
		}
		mv.OccurredAt = occ.Format("2006-01-02")
		out = append(out, mv)
	}
	c.JSON(http.StatusOK, gin.H{"movements": out})
}
