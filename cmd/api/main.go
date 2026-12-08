package main

import (
	"log"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/bhagyanshgarg/notes-api/internal/config"
	"github.com/bhagyanshgarg/notes-api/internal/database"
	"github.com/bhagyanshgarg/notes-api/internal/handler"
	"github.com/bhagyanshgarg/notes-api/internal/repository"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err) // exits with code 1
	}
	setupLogging(cfg.LogLevel)

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		log.Fatal(err)
	}
	slog.Info("connected to PostgreSQL, notes table ready")

	noteHandler := handler.NewNoteHandler(service.NewNoteService(repository.NewGormNoteRepository(db)))

	if cfg.LogLevel != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	userRepo := repository.NewGormUserRepository(db)
	authHandler := handler.NewAuthHandler(service.NewAuthService(userRepo, repository.NewGormRefreshTokenRepository(db), cfg.JWTSecret))
	adminHandler := handler.NewAdminHandler(service.NewUserService(userRepo))

	r := handler.NewRouter(noteHandler, authHandler, adminHandler, handler.Options{
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		TrustedProxies:     cfg.TrustedProxies,
		RateLimit:          100, // requests per minute per client IP, all routes
		LoginRateLimit:     5,   // login attempts per minute per client IP
		Window:             time.Minute,
	})

	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}

// setupLogging applies LOG_LEVEL (already validated by config) to the default logger.
func setupLogging(level string) {
	var l slog.Level
	_ = l.UnmarshalText([]byte(level))
	slog.SetLogLoggerLevel(l)
}
