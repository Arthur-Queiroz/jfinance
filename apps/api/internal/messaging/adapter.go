package messaging

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

type ChannelType string

const (
	ChannelTelegram ChannelType = "telegram"
	ChannelWhatsApp ChannelType = "whatsapp"
)

type IncomingMessage struct {
	Channel        ChannelType
	ExternalUserID string
	Username       string
	MessageID      string
	CallbackID     string
	Text           string
	CallbackData   string
}

type ActionButton struct {
	Label        string
	CallbackData string
}

type OutgoingMessage struct {
	Text    string
	Buttons []ActionButton
}

type ChannelAdapter interface {
	ParseWebhook(r *http.Request) (*IncomingMessage, error)
	SendMessage(ctx context.Context, externalUserID string, msg OutgoingMessage) error
	AnswerCallback(ctx context.Context, callbackID string, text string) error
	ClearButtons(ctx context.Context, externalUserID string, messageID string) error
}

type TelegramAdapter struct {
	botToken      string
	webhookSecret string
	httpClient    *http.Client
}

func NewTelegramAdapter(botToken, webhookSecret string) *TelegramAdapter {
	return &TelegramAdapter{
		botToken:      botToken,
		webhookSecret: webhookSecret,
		httpClient:    &http.Client{Timeout: 15 * time.Second},
	}
}

type telegramUpdate struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		MessageID int64 `json:"message_id"`
		Chat      struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
			Type     string `json:"type"`
		} `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
	CallbackQuery *struct {
		ID      string `json:"id"`
		Data    string `json:"data"`
		From    struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"from"`
		Message *struct {
			MessageID int64 `json:"message_id"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

func (a *TelegramAdapter) ValidateSecret(r *http.Request) bool {
	if a.webhookSecret == "" {
		return true
	}
	return r.Header.Get("X-Telegram-Bot-Api-Secret-Token") == a.webhookSecret
}

func (a *TelegramAdapter) ParseWebhook(r *http.Request) (*IncomingMessage, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	var upd telegramUpdate
	if err := json.Unmarshal(body, &upd); err != nil {
		return nil, err
	}
	if upd.CallbackQuery != nil {
		chatID := upd.CallbackQuery.From.ID
		msgID := ""
		if upd.CallbackQuery.Message != nil {
			chatID = upd.CallbackQuery.Message.Chat.ID
			msgID = strconv.FormatInt(upd.CallbackQuery.Message.MessageID, 10)
		}
		return &IncomingMessage{
			Channel:        ChannelTelegram,
			ExternalUserID: strconv.FormatInt(chatID, 10),
			Username:       upd.CallbackQuery.From.Username,
			MessageID:      msgID,
			CallbackID:     upd.CallbackQuery.ID,
			CallbackData:   upd.CallbackQuery.Data,
		}, nil
	}
	if upd.Message != nil {
		return &IncomingMessage{
			Channel:        ChannelTelegram,
			ExternalUserID: strconv.FormatInt(upd.Message.Chat.ID, 10),
			Username:       upd.Message.Chat.Username,
			MessageID:      strconv.FormatInt(upd.Message.MessageID, 10),
			Text:           upd.Message.Text,
		}, nil
	}
	return nil, nil
}

func (a *TelegramAdapter) SendMessage(ctx context.Context, externalUserID string, msg OutgoingMessage) error {
	if a.botToken == "" {
		return nil
	}
	payload := map[string]any{
		"chat_id": externalUserID,
		"text":    msg.Text,
	}
	if len(msg.Buttons) > 0 {
		var rows [][]map[string]string
		var row []map[string]string
		for _, b := range msg.Buttons {
			row = append(row, map[string]string{
				"text":          b.Label,
				"callback_data": b.CallbackData,
			})
			if len(row) == 3 {
				rows = append(rows, row)
				row = nil
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
		payload["reply_markup"] = map[string]any{
			"inline_keyboard": rows,
		}
	}
	return a.post(ctx, "sendMessage", payload)
}

func (a *TelegramAdapter) AnswerCallback(ctx context.Context, callbackID string, text string) error {
	if a.botToken == "" || callbackID == "" {
		return nil
	}
	return a.post(ctx, "answerCallbackQuery", map[string]any{
		"callback_query_id": callbackID,
		"text":              text,
	})
}

func (a *TelegramAdapter) ClearButtons(ctx context.Context, externalUserID string, messageID string) error {
	if a.botToken == "" || messageID == "" {
		return nil
	}
	msgInt, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return nil
	}
	return a.post(ctx, "editMessageReplyMarkup", map[string]any{
		"chat_id":      externalUserID,
		"message_id":   msgInt,
		"reply_markup": map[string]any{"inline_keyboard": [][]any{}},
	})
}

func (a *TelegramAdapter) post(ctx context.Context, method string, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("https://api.telegram.org/bot%s/%s", a.botToken, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram %s failed (%d): %s", method, resp.StatusCode, string(b))
	}
	return nil
}
