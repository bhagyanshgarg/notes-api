package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/bhagyanshgarg/notes-api/internal/config"
	"github.com/bhagyanshgarg/notes-api/internal/database"
	"github.com/bhagyanshgarg/notes-api/internal/handler"
	"github.com/bhagyanshgarg/notes-api/internal/logger"
	"github.com/bhagyanshgarg/notes-api/internal/repository"
	"github.com/bhagyanshgarg/notes-api/internal/server"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

const shutdownTimeout = 10 * time.Second

func main() {
	cfg, err := config.Load()
	if err != nil {
		// No logger yet (it needs the config), so use a plain production one.
		boot, _ := zap.NewProduction()
		boot.Fatal("invalid configuration", zap.Error(err)) // exits with code 1
	}
	log, err := logger.New(cfg.AppEnv, cfg.LogLevel)
	if err != nil {
		boot, _ := zap.NewProduction()
		boot.Fatal("logger", zap.Error(err))
	}
	defer func() { _ = log.Sync() }()
	for _, w := range cfg.Warnings {
		log.Warn(w)
	}

	if err := run(cfg, log); err != nil {
		log.Fatal("server stopped", zap.Error(err))
	}
}

func run(cfg config.Config, log *zap.Logger) error {
	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close(db) }()
	if err := database.Migrate(db); err != nil {
		return err
	}
	log.Info("connected to PostgreSQL, tables ready")

	gin.SetMode(gin.ReleaseMode) // gin's own console banner is replaced by our structured logs
	userRepo := repository.NewGormUserRepository(db)
	r := handler.NewRouter(
		handler.NewNoteHandler(service.NewNoteService(repository.NewGormNoteRepository(db))),
		handler.NewAuthHandler(service.NewAuthService(userRepo, repository.NewGormRefreshTokenRepository(db), cfg.JWTSecret)),
		handler.NewAdminHandler(service.NewUserService(userRepo)),
		handler.Options{
			CORSAllowedOrigins: cfg.CORSAllowedOrigins,
			TrustedProxies:     cfg.TrustedProxies,
			RateLimit:          100, // requests per minute per client IP, all routes
			LoginRateLimit:     5,   // login attempts per minute per client IP
			Window:             time.Minute,
			Logger:             log,
			Ready:              func(ctx context.Context) error { return database.Ping(ctx, db) },
		})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Ctrl+C (SIGINT) or SIGTERM (what Docker and Kubernetes send) starts a graceful shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, srv, shutdownTimeout, log)
}
