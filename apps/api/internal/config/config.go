package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port                  string
	DatabaseURL           string
	JWTSecret             string
	MaxUsers              int
	Timezone              string
	Location              *time.Location
	GeminiAPIKey          string
	GeminiModel           string
	TelegramBotToken      string
	TelegramWebhookSecret string
	PublicBaseURL         string
}

func Load() (*Config, error) {
	tz := getEnv("TZ", "America/Sao_Paulo")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("America/Sao_Paulo", -3*3600)
	}

	maxUsers := 1
	if v := os.Getenv("MAX_USERS"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			maxUsers = parsed
		}
	}

	cfg := &Config{
		Port:                  getEnv("PORT", "8080"),
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		JWTSecret:             os.Getenv("JWT_SECRET"),
		MaxUsers:              maxUsers,
		Timezone:              tz,
		Location:              loc,
		GeminiAPIKey:          os.Getenv("GEMINI_API_KEY"),
		GeminiModel:           getEnv("GEMINI_MODEL", "gemini-flash-latest"),
		TelegramBotToken:      os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramWebhookSecret: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
		PublicBaseURL:         getEnv("PUBLIC_BASE_URL", "https://jfinance.devarthur.com.br"),
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.JWTSecret == "" {
		return nil, fmt.Errorf("JWT_SECRET is required")
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
