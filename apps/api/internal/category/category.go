package category

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

type Category struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Type      string    `json:"type"`
	Icon      string    `json:"icon"`
	Color     string    `json:"color"`
	Keywords  []string  `json:"keywords"`
	CreatedAt time.Time `json:"created_at"`
}

type DefaultCategory struct {
	Type     string
	Slug     string
	Name     string
	Icon     string
	Color    string
	Keywords []string
}

var DefaultCategories = []DefaultCategory{
	{Type: "expense", Slug: "alimentacao", Name: "Alimentação (Mercado)", Icon: "shopping-cart", Color: "#10b981", Keywords: []string{"mercado", "supermercado", "atacadao", "assai", "padaria", "acougue", "hortifruti"}},
	{Type: "expense", Slug: "restaurantes-delivery", Name: "Restaurantes & Delivery", Icon: "utensils", Color: "#f59e0b", Keywords: []string{"ifood", "rappi", "restaurante", "almoco", "jantar", "lanche", "cafe", "bar"}},
	{Type: "expense", Slug: "moradia", Name: "Moradia & Contas", Icon: "home", Color: "#3b82f6", Keywords: []string{"aluguel", "condominio", "energia", "luz", "agua", "gas", "internet", "claro", "vivo"}},
	{Type: "expense", Slug: "transporte", Name: "Transporte", Icon: "car", Color: "#6366f1", Keywords: []string{"uber", "99", "combustivel", "gasolina", "posto", "estacionamento", "pedagio", "metro"}},
	{Type: "expense", Slug: "saude", Name: "Saúde & Bem-estar", Icon: "heart-pulse", Color: "#ec4899", Keywords: []string{"farmacia", "drogasil", "droga raia", "consulta", "exame", "academia", "plano de saude"}},
	{Type: "expense", Slug: "lazer-assinaturas", Name: "Lazer & Assinaturas", Icon: "tv", Color: "#8b5cf6", Keywords: []string{"netflix", "spotify", "prime", "youtube", "cinema", "ingresso", "steam", "jogo"}},
	{Type: "expense", Slug: "compras-vestuario", Name: "Compras & Vestuário", Icon: "shopping-bag", Color: "#f43f5e", Keywords: []string{"amazon", "mercado livre", "shopee", "shein", "roupa", "tenis", "eletronico"}},
	{Type: "expense", Slug: "educacao", Name: "Educação", Icon: "graduation-cap", Color: "#06b6d4", Keywords: []string{"curso", "udemy", "livro", "faculdade", "escola", "mensalidade"}},
	{Type: "expense", Slug: "servicos-taxas", Name: "Serviços & Taxas", Icon: "wrench", Color: "#f97316", Keywords: []string{"tarifa", "anuidade", "pet", "veterinario", "cabeleireiro", "manutencao"}},
	{Type: "expense", Slug: "outros-despesas", Name: "Outros (Despesas)", Icon: "tag", Color: "#64748b", Keywords: []string{}},
	{Type: "income", Slug: "salario", Name: "Salário", Icon: "briefcase", Color: "#10b981", Keywords: []string{"salario", "pagamento", "holerite", "adiantamento"}},
	{Type: "income", Slug: "beneficios", Name: "Vales & Benefícios (VA/VR)", Icon: "credit-card", Color: "#14b8a6", Keywords: []string{"vale alimentacao", "vale refeicao", "alelo", "sodexo", "ticket", "flash", "caju"}},
	{Type: "income", Slug: "freelas-extras", Name: "Freelas & Renda Extra", Icon: "sparkles", Color: "#22c55e", Keywords: []string{"freela", "freelance", "pix recebido", "reembolso", "venda"}},
	{Type: "income", Slug: "rendimentos", Name: "Rendimentos", Icon: "trending-up", Color: "#84cc16", Keywords: []string{"rendimento", "dividendos", "juros", "cdi", "caixinha"}},
	{Type: "income", Slug: "outros-receitas", Name: "Outras Receitas", Icon: "plus-circle", Color: "#64748b", Keywords: []string{}},
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func SeedDefaultsTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	for _, cat := range DefaultCategories {
		_, err := tx.Exec(ctx, `
			INSERT INTO categories (user_id, name, slug, type, icon, color, keywords)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (user_id, slug, type) DO NOTHING
		`, userID, cat.Name, cat.Slug, cat.Type, cat.Icon, cat.Color, cat.Keywords)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, catType string) ([]Category, error) {
	query := `
		SELECT id, user_id, name, slug, type, icon, color, keywords, created_at
		FROM categories
		WHERE user_id = $1
	`
	args := []any{userID}
	if catType == "expense" || catType == "income" {
		query += ` AND type = $2`
		args = append(args, catType)
	}
	query += ` ORDER BY type ASC, name ASC`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Category, 0)
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.UserID, &c.Name, &c.Slug, &c.Type, &c.Icon, &c.Color, &c.Keywords, &c.CreatedAt); err != nil {
			return nil, err
		}
		if c.Keywords == nil {
			c.Keywords = []string{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) FindBySlug(ctx context.Context, userID uuid.UUID, slug string) (*Category, error) {
	var c Category
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, name, slug, type, icon, color, keywords, created_at
		FROM categories
		WHERE user_id = $1 AND LOWER(slug) = LOWER($2)
		LIMIT 1
	`, userID, strings.TrimSpace(slug)).Scan(&c.ID, &c.UserID, &c.Name, &c.Slug, &c.Type, &c.Icon, &c.Color, &c.Keywords, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func NormalizeText(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	result, _, err := transform.String(t, strings.ToLower(strings.TrimSpace(s)))
	if err != nil {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return result
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func Slugify(s string) string {
	normStr := NormalizeText(s)
	slug := strings.Trim(slugRe.ReplaceAllString(normStr, "-"), "-")
	if slug == "" {
		return "categoria"
	}
	return slug
}

func MatchByKeywords(categories []Category, txType, description string) *Category {
	normDesc := NormalizeText(description)
	if normDesc == "" {
		return nil
	}
	var best *Category
	bestLen := 0
	for i := range categories {
		c := &categories[i]
		if txType != "" && c.Type != txType {
			continue
		}
		for _, kw := range c.Keywords {
			nkw := NormalizeText(kw)
			if nkw == "" {
				continue
			}
			if strings.Contains(normDesc, nkw) && len(nkw) > bestLen {
				best = c
				bestLen = len(nkw)
			}
		}
	}
	return best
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
	cats, err := h.svc.List(c.Request.Context(), userID, c.Query("type"))
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar categorias")
		return
	}
	c.JSON(http.StatusOK, gin.H{"categories": cats})
}

type createCategoryReq struct {
	Name     string   `json:"name" binding:"required"`
	Slug     string   `json:"slug"`
	Type     string   `json:"type" binding:"required"`
	Icon     string   `json:"icon"`
	Color    string   `json:"color"`
	Keywords []string `json:"keywords"`
}

func (h *Handler) Create(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req createCategoryReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos para categoria")
		return
	}
	if req.Type != "expense" && req.Type != "income" {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Tipo deve ser 'expense' ou 'income'")
		return
	}
	slug := req.Slug
	if strings.TrimSpace(slug) == "" {
		slug = Slugify(req.Name)
	} else {
		slug = Slugify(slug)
	}
	icon := strings.TrimSpace(req.Icon)
	if icon == "" {
		icon = "tag"
	}
	color := strings.TrimSpace(req.Color)
	if color == "" {
		color = "#64748b"
	}
	keywords := cleanStringSlice(req.Keywords)

	var cat Category
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		INSERT INTO categories (user_id, name, slug, type, icon, color, keywords)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, user_id, name, slug, type, icon, color, keywords, created_at
	`, userID, strings.TrimSpace(req.Name), slug, req.Type, icon, color, keywords).Scan(
		&cat.ID, &cat.UserID, &cat.Name, &cat.Slug, &cat.Type, &cat.Icon, &cat.Color, &cat.Keywords, &cat.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "unique") || strings.Contains(err.Error(), "duplicate") {
			httputil.WriteError(c, http.StatusConflict, "CONFLICT", "Já existe uma categoria com esse slug")
			return
		}
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao criar categoria")
		return
	}
	c.JSON(http.StatusCreated, cat)
}

type updateCategoryReq struct {
	Name     *string   `json:"name"`
	Icon     *string   `json:"icon"`
	Color    *string   `json:"color"`
	Keywords *[]string `json:"keywords"`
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
	var req updateCategoryReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Dados inválidos")
		return
	}

	var cur Category
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		SELECT id, user_id, name, slug, type, icon, color, keywords, created_at
		FROM categories WHERE id = $1 AND user_id = $2
	`, id, userID).Scan(&cur.ID, &cur.UserID, &cur.Name, &cur.Slug, &cur.Type, &cur.Icon, &cur.Color, &cur.Keywords, &cur.CreatedAt)
	if err != nil {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Categoria não encontrada")
		return
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		cur.Name = strings.TrimSpace(*req.Name)
	}
	if req.Icon != nil && strings.TrimSpace(*req.Icon) != "" {
		cur.Icon = strings.TrimSpace(*req.Icon)
	}
	if req.Color != nil && strings.TrimSpace(*req.Color) != "" {
		cur.Color = strings.TrimSpace(*req.Color)
	}
	if req.Keywords != nil {
		cur.Keywords = cleanStringSlice(*req.Keywords)
	}

	err = h.svc.pool.QueryRow(c.Request.Context(), `
		UPDATE categories
		SET name = $1, icon = $2, color = $3, keywords = $4
		WHERE id = $5 AND user_id = $6
		RETURNING id, user_id, name, slug, type, icon, color, keywords, created_at
	`, cur.Name, cur.Icon, cur.Color, cur.Keywords, id, userID).Scan(
		&cur.ID, &cur.UserID, &cur.Name, &cur.Slug, &cur.Type, &cur.Icon, &cur.Color, &cur.Keywords, &cur.CreatedAt,
	)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao atualizar categoria")
		return
	}
	c.JSON(http.StatusOK, cur)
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
	tag, err := h.svc.pool.Exec(c.Request.Context(), `DELETE FROM categories WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao remover categoria")
		return
	}
	if tag.RowsAffected() == 0 {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Categoria não encontrada")
		return
	}
	c.Status(http.StatusNoContent)
}

func cleanStringSlice(in []string) []string {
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
