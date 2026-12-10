package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/account"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/ai"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/auth"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/budget"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/category"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/config"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/db"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/importer"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/messaging"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/recurring"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/report"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/savings"
	"github.com/Arthur-Queiroz/jfinance/apps/api/internal/transaction"
	"github.com/gin-gonic/gin"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.ConnectAndMigrate(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database init error: %v", err)
	}
	defer pool.Close()

	// Core services
	authSvc := auth.NewService(pool, cfg)
	catSvc := category.NewService(pool)
	accSvc := account.NewService(pool, cfg.Location)
	txSvc := transaction.NewService(pool, accSvc, cfg.Location)
	recSvc := recurring.NewService(pool, txSvc, cfg.Location)
	savSvc := savings.NewService(pool, cfg.Location)
	budSvc := budget.NewService(pool, accSvc, savSvc, recSvc, cfg.Location)
	aiSvc := ai.NewService(pool, cfg, authSvc, accSvc, catSvc, txSvc, budSvc, savSvc)
	impSvc := importer.NewService(pool, accSvc, catSvc, aiSvc)
	tgAdapter := messaging.NewTelegramAdapter(cfg.TelegramBotToken, cfg.TelegramWebhookSecret)
	msgSvc := messaging.NewService(pool, tgAdapter, aiSvc, catSvc)

	// Start background recurring rules ticker
	recSvc.StartTicker(ctx)

	// Handlers
	authH := auth.NewHandler(authSvc)
	catH := category.NewHandler(catSvc)
	accH := account.NewHandler(accSvc)
	txH := transaction.NewHandler(txSvc)
	recH := recurring.NewHandler(recSvc)
	savH := savings.NewHandler(savSvc)
	budH := budget.NewHandler(budSvc)
	repH := report.NewHandler(txSvc)
	impH := importer.NewHandler(impSvc)
	msgH := messaging.NewHandler(msgSvc)
	aiH := ai.NewHandler(aiSvc)

	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.Use(func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	api := r.Group("/api")
	{
		api.GET("/health", func(c *gin.Context) {
			if err := pool.Ping(c.Request.Context()); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy", "error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"status": "ok", "time": time.Now().In(cfg.Location).Format(time.RFC3339)})
		})

		// Public auth endpoints
		api.GET("/auth/status", authH.Status)
		api.POST("/auth/setup", authH.Setup)
		api.POST("/auth/login", authH.Login)

		// Public webhooks
		api.POST("/webhooks/telegram", msgH.TelegramWebhook)
		api.POST("/webhooks/whatsapp", msgH.WhatsAppWebhook)

		// Authenticated routes
		priv := api.Group("")
		priv.Use(authSvc.Middleware())
		{
			priv.GET("/auth/me", authH.Me)
			priv.PATCH("/auth/preferences", authH.UpdatePreferences)

			priv.GET("/accounts", accH.List)
			priv.POST("/accounts", accH.Create)
			priv.PATCH("/accounts/:id", accH.Update)

			priv.GET("/categories", catH.List)
			priv.POST("/categories", catH.Create)
			priv.PATCH("/categories/:id", catH.Update)
			priv.DELETE("/categories/:id", catH.Delete)

			priv.GET("/transactions", txH.List)
			priv.POST("/transactions", txH.Create)
			priv.PATCH("/transactions/:id", txH.Update)
			priv.DELETE("/transactions/:id", txH.Delete)

			priv.GET("/installments", txH.ListInstallments)
			priv.POST("/installments", txH.CreateInstallment)
			priv.POST("/installments/:id/advance", txH.AdvanceInstallment)
			priv.DELETE("/installments/:id", txH.DeleteInstallment)

			priv.GET("/recurring", recH.List)
			priv.POST("/recurring", recH.Create)
			priv.PATCH("/recurring/:id", recH.Update)
			priv.DELETE("/recurring/:id", recH.Delete)

			priv.GET("/dashboard", budH.Dashboard)
			priv.GET("/budgets", budH.List)
			priv.PUT("/budgets", budH.Upsert)
			priv.DELETE("/budgets/:id", budH.Delete)

			priv.GET("/reports/export", repH.Export)

			priv.GET("/savings", savH.List)
			priv.POST("/savings", savH.Create)
			priv.PATCH("/savings/:id", savH.Update)
			priv.POST("/savings/:id/movements", savH.AddMovement)
			priv.GET("/savings/:id/movements", savH.ListMovements)

			priv.POST("/imports/preview", impH.Preview)
			priv.POST("/imports/confirm", impH.Confirm)
			priv.GET("/imports", impH.List)

			priv.GET("/channels", msgH.ListChannels)
			priv.POST("/channels/pairing-code", msgH.CreatePairingCode)
			priv.DELETE("/channels/:id", msgH.DeleteChannel)

			priv.POST("/ai/chat", aiH.Chat)
		}
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("JFinance API listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
