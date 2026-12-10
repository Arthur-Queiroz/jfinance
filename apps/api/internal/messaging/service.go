package messaging

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/ai"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/category"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/httputil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UserChannel struct {
	ID         uuid.UUID       `json:"id"`
	UserID     uuid.UUID       `json:"user_id"`
	Channel    string          `json:"channel"`
	ExternalID string          `json:"external_id"`
	Metadata   json.RawMessage `json:"metadata"`
	IsActive   bool            `json:"is_active"`
	CreatedAt  time.Time       `json:"created_at"`
}

type Service struct {
	pool     *pgxpool.Pool
	telegram *TelegramAdapter
	aiSvc    *ai.Service
	catSvc   *category.Service
}

func NewService(pool *pgxpool.Pool, tg *TelegramAdapter, aiSvc *ai.Service, catSvc *category.Service) *Service {
	return &Service{
		pool:     pool,
		telegram: tg,
		aiSvc:    aiSvc,
		catSvc:   catSvc,
	}
}

func (s *Service) HandleIncoming(ctx context.Context, adapter ChannelAdapter, msg *IncomingMessage) error {
	if msg == nil {
		return nil
	}

	// Pairing command: /vincular 849201
	trimmed := strings.TrimSpace(msg.Text)
	if strings.HasPrefix(strings.ToLower(trimmed), "/vincular") {
		parts := strings.Fields(trimmed)
		if len(parts) < 2 {
			return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
				Text: "Use o formato: /vincular <código>\nGere o código em Configurações no Web App do JFinance.",
			})
		}
		code := strings.TrimSpace(parts[1])
		return s.pairChannel(ctx, adapter, msg, code)
	}

	if strings.EqualFold(trimmed, "/start") {
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
			Text: "👋 Bem-vindo ao JFinance!\n\nPara conectar sua conta, gere um código em Configurações no Web App e envie:\n/vincular <código>\n\nDepois é só mandar gastos como \"almoço 38,50 no vr\" ou perguntas como \"quanto gastei com alimentação esse mês?\".",
		})
	}

	// Look up linked user
	var userID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT user_id FROM user_channels
		WHERE channel = $1 AND external_id = $2 AND is_active = true
	`, string(msg.Channel), msg.ExternalUserID).Scan(&userID)
	if err != nil {
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
			Text: "🔒 Conta não vinculada.\nAcesse o JFinance Web App → Configurações → Telegram, gere um código e envie aqui: /vincular <código>",
		})
	}

	// Inline button callback
	if msg.CallbackData != "" {
		return s.handleCallback(ctx, adapter, userID, msg)
	}

	if trimmed == "" {
		return nil
	}

	reply, err := s.aiSvc.HandleMessage(ctx, userID, trimmed, string(msg.Channel))
	if err != nil {
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
			Text: "⚠️ Não consegui processar agora: " + err.Error(),
		})
	}

	btns := make([]ActionButton, 0, len(reply.Buttons))
	for _, b := range reply.Buttons {
		btns = append(btns, ActionButton{Label: b.Label, CallbackData: b.CallbackData})
	}
	return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
		Text:    reply.Text,
		Buttons: btns,
	})
}

func (s *Service) pairChannel(ctx context.Context, adapter ChannelAdapter, msg *IncomingMessage, code string) error {
	var userID uuid.UUID
	var expiresAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT user_id, expires_at FROM channel_pairing_codes
		WHERE code = $1 AND channel = $2
	`, code, string(msg.Channel)).Scan(&userID, &expiresAt)
	if err != nil || time.Now().UTC().After(expiresAt) {
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
			Text: "❌ Código inválido ou expirado. Gere um novo código em Configurações no Web App.",
		})
	}

	meta, _ := json.Marshal(map[string]any{"username": msg.Username})
	_, err = s.pool.Exec(ctx, `
		INSERT INTO user_channels (user_id, channel, external_id, metadata, is_active)
		VALUES ($1, $2, $3, $4, true)
		ON CONFLICT (channel, external_id)
		DO UPDATE SET user_id = EXCLUDED.user_id, metadata = EXCLUDED.metadata, is_active = true
	`, userID, string(msg.Channel), msg.ExternalUserID, meta)
	if err != nil {
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{Text: "Erro ao vincular conta."})
	}
	_, _ = s.pool.Exec(ctx, `DELETE FROM channel_pairing_codes WHERE code = $1`, code)

	return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
		Text: "✅ Conta vinculada com sucesso!\nAgora você pode registrar gastos (ex: \"almoço 35 no vr\", \"tênis 4x de 120 no nubank\") ou consultar seus gastos e saldos por aqui.",
	})
}

func (s *Service) handleCallback(ctx context.Context, adapter ChannelAdapter, userID uuid.UUID, msg *IncomingMessage) error {
	data := msg.CallbackData
	parts := strings.Split(data, ":")
	action := parts[0]

	switch action {
	case "ok":
		if len(parts) > 1 {
			if id, err := uuid.Parse(parts[1]); err == nil {
				_, _ = s.pool.Exec(ctx, `UPDATE transactions SET status = 'confirmed' WHERE id = $1 AND user_id = $2`, id, userID)
			}
		}
		_ = adapter.ClearButtons(ctx, msg.ExternalUserID, msg.MessageID)
		return adapter.AnswerCallback(ctx, msg.CallbackID, "Confirmado!")

	case "undo":
		if len(parts) > 1 {
			if id, err := uuid.Parse(parts[1]); err == nil {
				_, _ = s.pool.Exec(ctx, `DELETE FROM transactions WHERE id = $1 AND user_id = $2`, id, userID)
			}
		}
		_ = adapter.ClearButtons(ctx, msg.ExternalUserID, msg.MessageID)
		_ = adapter.AnswerCallback(ctx, msg.CallbackID, "Lançamento desfeito!")
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{Text: "🗑️ Lançamento removido."})

	case "undogrp":
		if len(parts) > 1 {
			if id, err := uuid.Parse(parts[1]); err == nil {
				_, _ = s.pool.Exec(ctx, `DELETE FROM installment_groups WHERE id = $1 AND user_id = $2`, id, userID)
			}
		}
		_ = adapter.ClearButtons(ctx, msg.ExternalUserID, msg.MessageID)
		_ = adapter.AnswerCallback(ctx, msg.CallbackID, "Parcelamento desfeito!")
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{Text: "🗑️ Parcelamento removido."})

	case "undom":
		if len(parts) > 1 {
			for _, rawID := range strings.Split(parts[1], ",") {
				if id, err := uuid.Parse(rawID); err == nil {
					_, _ = s.pool.Exec(ctx, `DELETE FROM transactions WHERE id = $1 AND user_id = $2`, id, userID)
				}
			}
		}
		_ = adapter.ClearButtons(ctx, msg.ExternalUserID, msg.MessageID)
		_ = adapter.AnswerCallback(ctx, msg.CallbackID, "Lançamentos desfeitos!")
		return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{Text: "🗑️ Todos os lançamentos desse turno foram removidos."})

	case "cat":
		if len(parts) > 1 {
			txID := parts[1]
			cats, _ := s.catSvc.List(ctx, userID, "expense")
			limit := 6
			if len(cats) < limit {
				limit = len(cats)
			}
			btns := make([]ActionButton, 0, limit)
			for i := 0; i < limit; i++ {
				cb := "sc:" + txID[:8] + ":" + cats[i].Slug
				if len(cb) <= 64 {
					btns = append(btns, ActionButton{Label: cats[i].Name, CallbackData: cb})
				}
			}
			_ = adapter.AnswerCallback(ctx, msg.CallbackID, "Escolha a nova categoria")
			return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{
				Text:    "🏷️ Escolha a nova categoria:",
				Buttons: btns,
			})
		}

	case "sc":
		// sc:<tx_prefix8>:<cat_slug>
		if len(parts) >= 3 {
			prefix := parts[1]
			slug := parts[2]
			cat, err := s.catSvc.FindBySlug(ctx, userID, slug)
			if err == nil && cat != nil {
				_, _ = s.pool.Exec(ctx, `
					UPDATE transactions SET category_id = $1, status = 'confirmed'
					WHERE user_id = $2 AND id::text LIKE $3
				`, cat.ID, userID, prefix+"%")
				_ = adapter.ClearButtons(ctx, msg.ExternalUserID, msg.MessageID)
				_ = adapter.AnswerCallback(ctx, msg.CallbackID, "Categoria atualizada!")
				return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{Text: "✅ Categoria alterada para " + cat.Name})
			}
		}

	case "pickacc":
		if len(parts) >= 3 {
			txID, err1 := uuid.Parse(parts[1])
			accID, err2 := uuid.Parse(parts[2])
			if err1 == nil && err2 == nil {
				_, _ = s.pool.Exec(ctx, `
					UPDATE transactions SET account_id = $1, status = 'confirmed'
					WHERE id = $2 AND user_id = $3
				`, accID, txID, userID)
				_ = adapter.ClearButtons(ctx, msg.ExternalUserID, msg.MessageID)
				_ = adapter.AnswerCallback(ctx, msg.CallbackID, "Conta selecionada!")
				return adapter.SendMessage(ctx, msg.ExternalUserID, OutgoingMessage{Text: "✅ Conta atualizada e lançamento confirmado!"})
			}
		}
	}

	return adapter.AnswerCallback(ctx, msg.CallbackID, "Ok")
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) ListChannels(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT id, user_id, channel, external_id, metadata, is_active, created_at
		FROM user_channels
		WHERE user_id = $1
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao listar canais")
		return
	}
	defer rows.Close()

	out := make([]UserChannel, 0)
	for rows.Next() {
		var ch UserChannel
		if err := rows.Scan(&ch.ID, &ch.UserID, &ch.Channel, &ch.ExternalID, &ch.Metadata, &ch.IsActive, &ch.CreatedAt); err == nil {
			out = append(out, ch)
		}
	}
	c.JSON(http.StatusOK, gin.H{"channels": out})
}

type pairingCodeReq struct {
	Channel string `json:"channel"`
}

func (h *Handler) CreatePairingCode(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	var req pairingCodeReq
	_ = c.ShouldBindJSON(&req)
	channel := req.Channel
	if channel == "" {
		channel = string(ChannelTelegram)
	}
	if channel != "telegram" && channel != "whatsapp" {
		httputil.WriteError(c, http.StatusBadRequest, "VALIDATION_ERROR", "Canal inválido")
		return
	}

	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	code := fmt.Sprintf("%06d", n.Int64()+100000)
	expiresAt := time.Now().UTC().Add(10 * time.Minute)

	_, err := h.svc.pool.Exec(c.Request.Context(), `
		INSERT INTO channel_pairing_codes (code, user_id, channel, expires_at)
		VALUES ($1, $2, $3, $4)
	`, code, userID, channel, expiresAt)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao gerar código")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"code":       code,
		"channel":    channel,
		"command":    "/vincular " + code,
		"expires_at": expiresAt,
	})
}

func (h *Handler) DeleteChannel(c *gin.Context) {
	userID, ok := httputil.MustUserID(c)
	if !ok {
		return
	}
	id, ok := httputil.ParseUUIDParam(c, "id")
	if !ok {
		return
	}
	tag, err := h.svc.pool.Exec(c.Request.Context(), `DELETE FROM user_channels WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		httputil.WriteError(c, http.StatusInternalServerError, "DB_ERROR", "Erro ao desvincular canal")
		return
	}
	if tag.RowsAffected() == 0 {
		httputil.WriteError(c, http.StatusNotFound, "NOT_FOUND", "Canal não encontrado")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) TelegramWebhook(c *gin.Context) {
	if !h.svc.telegram.ValidateSecret(c.Request) {
		httputil.WriteError(c, http.StatusUnauthorized, "INVALID_SECRET", "Webhook secret inválido")
		return
	}
	msg, err := h.svc.telegram.ParseWebhook(c.Request)
	if err != nil {
		httputil.WriteError(c, http.StatusBadRequest, "INVALID_PAYLOAD", "Payload inválido")
		return
	}
	if msg != nil {
		_ = h.svc.HandleIncoming(c.Request.Context(), h.svc.telegram, msg)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) WhatsAppWebhook(c *gin.Context) {
	httputil.WriteError(c, http.StatusNotImplemented, "NOT_IMPLEMENTED", "WhatsApp Adapter reservado para a Fase 2")
}
