package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/category"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/config"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type Preferences struct {
	Theme                   string `json:"theme,omitempty"`
	DefaultCheckingAccount  string `json:"default_checking_account_id,omitempty"`
	DefaultCreditCard       string `json:"default_credit_card_id,omitempty"`
	NotifyBudget80Pct       bool   `json:"notify_budget_80pct,omitempty"`
}

type User struct {
	ID                uuid.UUID   `json:"id"`
	Name              string      `json:"name"`
	Email             string      `json:"email"`
	Role              string      `json:"role"`
	DailyRequestLimit int         `json:"daily_request_limit"`
	MonthlyTokenLimit int         `json:"monthly_token_limit"`
	Preferences       Preferences `json:"preferences"`
	CreatedAt         time.Time   `json:"created_at"`
}

type AIUsageSummary struct {
	DailyRequests     int `json:"daily_requests"`
	DailyRequestLimit int `json:"daily_request_limit"`
	MonthlyTokens     int `json:"monthly_tokens"`
	MonthlyTokenLimit int `json:"monthly_token_limit"`
}

type Service struct {
	pool *pgxpool.Pool
	cfg  *config.Config
}

func NewService(pool *pgxpool.Pool, cfg *config.Config) *Service {
	return &Service{pool: pool, cfg: cfg}
}

func (s *Service) GetUserPreferences(ctx context.Context, userID uuid.UUID) (Preferences, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT preferences FROM users WHERE id = $1`, userID).Scan(&raw)
	if err != nil {
		return Preferences{}, err
	}
	var p Preferences
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p)
	}
	return p, nil
}

func (s *Service) generateToken(userID uuid.UUID, role string) (string, time.Time, error) {
	expiresAt := time.Now().UTC().Add(30 * 24 * time.Hour)
	claims := jwt.MapClaims{
		"sub":  userID.String(),
		"role": role,
		"exp":  expiresAt.Unix(),
		"iat":  time.Now().UTC().Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(s.cfg.JWTSecret))
	return signed, expiresAt, err
}

func (s *Service) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			httputil.WriteError(c, http.StatusUnauthorized, "UNAUTHORIZED", "Token de autenticação ausente")
			c.Abort()
			return
		}
		tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
		token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, jwt.ErrTokenSignatureInvalid
			}
			return []byte(s.cfg.JWTSecret), nil
		})
		if err != nil || !token.Valid {
			httputil.WriteError(c, http.StatusUnauthorized, "UNAUTHORIZED", "Token inválido ou expirado")
			c.Abort()
			return
		}
		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			httputil.WriteError(c, http.StatusUnauthorized, "UNAUTHORIZED", "Claims inválidas")
			c.Abort()
			return
		}
		sub, _ := claims["sub"].(string)
		userID, err := uuid.Parse(sub)
		if err != nil {
			httputil.WriteError(c, http.StatusUnauthorized, "UNAUTHORIZED", "Usuário do token inválido")
			c.Abort()
			return
		}
		c.Set(httputil.ContextUserIDKey, userID)
		c.Next()
	}
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Status(c *gin.Context) {
	var count int
	if err := h.svc.pool.QueryRow(c.Request.Context(), `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao verificar status")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"needs_setup": count == 0,
		"can_signup":  count < h.svc.cfg.MaxUsers,
		"max_users":   h.svc.cfg.MaxUsers,
	})
}

type setupReq struct {
	Name     string `json:"name" binding:"required"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6"`
}

func (h *Handler) Setup(c *gin.Context) {
	var req setupReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Informe nome, e-mail válido e senha (mínimo 6 caracteres)")
		return
	}

	ctx := c.Request.Context()
	tx, err := h.svc.pool.Begin(ctx)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao iniciar transação")
		return
	}
	defer tx.Rollback(ctx)

	var count int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao verificar usuários")
		return
	}
	if count >= h.svc.cfg.MaxUsers {
		httputil.WriteError(c, http.StatusForbidden, "MAX_USERS_REACHED", "Limite máximo de usuários atingido")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro ao gerar hash da senha")
		return
	}

	role := "admin"
	if count > 0 {
		role = "member"
	}

	var u User
	var rawPrefs []byte
	email := strings.ToLower(strings.TrimSpace(req.Email))
	err = tx.QueryRow(ctx, `
		INSERT INTO users (name, email, password_hash, role)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, email, role, daily_request_limit, monthly_token_limit, preferences, created_at
	`, strings.TrimSpace(req.Name), email, string(hash), role).Scan(
		&u.ID, &u.Name, &u.Email, &u.Role, &u.DailyRequestLimit, &u.MonthlyTokenLimit, &rawPrefs, &u.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			httputil.WriteError(c, http.StatusConflict, "EMAIL_EXISTS", "Este e-mail já está cadastrado")
			return
		}
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao criar usuário")
		return
	}
	if len(rawPrefs) > 0 {
		_ = json.Unmarshal(rawPrefs, &u.Preferences)
	}

	if err := category.SeedDefaultsTx(ctx, tx, u.ID); err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao criar categorias padrão")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao confirmar cadastro")
		return
	}

	token, expiresAt, err := h.svc.generateToken(u.ID, u.Role)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro ao gerar token")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"token":      token,
		"expires_at": expiresAt,
		"user":       u,
	})
}

type loginReq struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

func (h *Handler) Login(c *gin.Context) {
	var req loginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "E-mail e senha são obrigatórios")
		return
	}

	var u User
	var passwordHash string
	var rawPrefs []byte
	email := strings.ToLower(strings.TrimSpace(req.Email))
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		SELECT id, name, email, password_hash, role, daily_request_limit, monthly_token_limit, preferences, created_at
		FROM users WHERE LOWER(email) = $1
	`, email).Scan(
		&u.ID, &u.Name, &u.Email, &passwordHash, &u.Role, &u.DailyRequestLimit, &u.MonthlyTokenLimit, &rawPrefs, &u.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha inválidos")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)); err != nil {
		httputil.WriteError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha inválidos")
		return
	}
	if len(rawPrefs) > 0 {
		_ = json.Unmarshal(rawPrefs, &u.Preferences)
	}

	token, expiresAt, err := h.svc.generateToken(u.ID, u.Role)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro ao gerar token")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":      token,
		"expires_at": expiresAt,
		"user":       u,
	})
}

func (h *Handler) Me(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()

	var u User
	var rawPrefs []byte
	err := h.svc.pool.QueryRow(ctx, `
		SELECT id, name, email, role, daily_request_limit, monthly_token_limit, preferences, created_at
		FROM users WHERE id = $1
	`, userID).Scan(
		&u.ID, &u.Name, &u.Email, &u.Role, &u.DailyRequestLimit, &u.MonthlyTokenLimit, &rawPrefs, &u.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Usuário não encontrado")
		return
	}
	if len(rawPrefs) > 0 {
		_ = json.Unmarshal(rawPrefs, &u.Preferences)
	}

	nowLocal := time.Now().In(h.svc.cfg.Location)
	dayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, h.svc.cfg.Location)
	monthStart := time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, h.svc.cfg.Location)

	var dailyReqs, monthlyTokens int
	_ = h.svc.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM ai_usage_logs WHERE user_id = $1 AND created_at >= $2
	`, userID, dayStart.UTC()).Scan(&dailyReqs)
	_ = h.svc.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(input_tokens + output_tokens), 0) FROM ai_usage_logs WHERE user_id = $1 AND created_at >= $2
	`, userID, monthStart.UTC()).Scan(&monthlyTokens)

	c.JSON(http.StatusOK, gin.H{
		"user": u,
		"ai_usage": AIUsageSummary{
			DailyRequests:     dailyReqs,
			DailyRequestLimit: u.DailyRequestLimit,
			MonthlyTokens:     monthlyTokens,
			MonthlyTokenLimit: u.MonthlyTokenLimit,
		},
	})
}

func (h *Handler) UpdatePreferences(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req Preferences
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Preferências inválidas")
		return
	}
	raw, err := json.Marshal(req)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro ao serializar preferências")
		return
	}
	_, err = h.svc.pool.Exec(c.Request.Context(), `UPDATE users SET preferences = $1 WHERE id = $2`, raw, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao salvar preferências")
		return
	}
	c.JSON(http.StatusOK, gin.H{"preferences": req})
}
