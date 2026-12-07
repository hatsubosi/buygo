package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/handler"
	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/service"
)

func main() {
	// 0. Setup structured logging
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	// 1. Load .env
	_ = godotenv.Load()

	port := envOrDefault("PORT", "8080")
	appEnv := os.Getenv("APP_ENV")

	siteOrigin, err := siteOriginFromEnv(appEnv, port, os.Getenv("BUYGO_SITE_ORIGIN"))
	if err != nil {
		slog.Error("Invalid site origin", "error", err)
		os.Exit(1)
	}

	devLogin, err := devLoginFromEnv(appEnv, os.Getenv("BUYGO_DEV_LOGIN"))
	if err != nil {
		slog.Error("Invalid dev login configuration", "error", err)
		os.Exit(1)
	}

	dbPassword := os.Getenv("DB_PASSWORD")

	if !isDevelopment(appEnv) {
		if dbPassword == "" {
			slog.Error("DB_PASSWORD is required in production")
			os.Exit(1)
		}
	} else if dbPassword == "" {
		dbPassword = "password"
	}

	// 1. DB Connection
	dbConfig := db.Config{
		Host:     envOrDefault("DB_HOST", "localhost"),
		Port:     envOrDefault("DB_PORT", "5432"),
		User:     envOrDefault("DB_USER", "buygo"),
		Password: dbPassword,
		DBName:   envOrDefault("DB_NAME", "buygo"),
		SSLMode:  envOrDefault("DB_SSLMODE", "disable"),
	}

	dbLogLevel, err := db.LogLevelFromEnv()
	if err != nil {
		slog.Error("Invalid database log configuration", "error", err)
		os.Exit(1)
	}
	dbConfig.LogLevel = dbLogLevel

	database, err := db.Connect(dbConfig)
	if err != nil {
		slog.Error("Failed to connect to database", "error", err)
		os.Exit(1)
	}

	// 2. Migrations are not run here: deployments run `migrate up` first.

	// 4. Repositories
	userRepo := postgres.NewUserRepository(database)
	sessionRepo := postgres.NewSessionRepository(database)
	accessTokenRepo := postgres.NewAccessTokenRepository(database)
	groupBuyRepo := postgres.NewGroupBuyRepository(database)
	eventRepo := postgres.NewEventRepository(database)

	// 5. Services
	sessionSvc := service.NewSessionService(userRepo, sessionRepo, accessTokenRepo, time.Now)
	authSvc := service.NewAuthService(userRepo)
	groupBuySvc := service.NewGroupBuyService(groupBuyRepo)
	eventSvc := service.NewEventService(eventRepo)

	// 6. Handlers
	authHandler := handler.NewAuthHandler(authSvc)
	groupBuyHandler := handler.NewGroupBuyHandler(groupBuySvc)
	eventHandler := handler.NewEventHandler(eventSvc)

	// 7. Interceptors
	authInterceptor := interceptor.NewAuthInterceptor(sessionSvc, interceptor.Config{
		SiteOrigin:   siteOrigin,
		SecureCookie: !isDevelopment(appEnv),
	})

	// 8. Router
	mux := http.NewServeMux()

	path, handler := buygov1connect.NewAuthServiceHandler(authHandler,
		connectHandlerOptions(authInterceptor.NewUnaryInterceptor())...)
	mux.Handle(path, handler)

	path, handler = buygov1connect.NewGroupBuyServiceHandler(groupBuyHandler,
		connectHandlerOptions(authInterceptor.NewUnaryInterceptor())...)
	mux.Handle(path, handler)

	path, handler = buygov1connect.NewEventServiceHandler(eventHandler,
		connectHandlerOptions(authInterceptor.NewUnaryInterceptor())...)
	mux.Handle(path, handler)

	registerAuthRoutes(mux, database, siteOrigin, appEnv, devLogin)

	// 9. Health Check
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		sqlDB, err := database.DB()
		if err != nil || sqlDB.Ping() != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			if _, writeErr := w.Write([]byte(`{"status":"unhealthy"}`)); writeErr != nil {
				log.Printf("failed to write health response: %v", writeErr)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if _, writeErr := w.Write([]byte(`{"status":"ok"}`)); writeErr != nil {
			log.Printf("failed to write health response: %v", writeErr)
		}
	})

	// 10. Expired sessions are purged at startup and then every 24 hours.
	purgeCtx, stopPurge := context.WithCancel(context.Background())
	purgeDone := make(chan struct{})
	go func() {
		defer close(purgeDone)
		runPeriodic(purgeCtx, 24*time.Hour, func(ctx context.Context) {
			n, err := sessionSvc.PurgeExpired(ctx, time.Now())
			if err != nil {
				if ctx.Err() == nil {
					slog.Error("Purging expired sessions failed", "error", err)
				}
				return
			}
			slog.Info("Purged expired sessions", "count", n)
		})
	}()

	// 11. Server with Graceful Shutdown. The site and the API share one
	// origin (A-13), so there is no CORS handler.
	rl := newRateLimiterFromEnv(os.Getenv("BUYGO_TRUSTED_PROXY") == "true")
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           h2c.NewHandler(rl(securityHeaders(mux)), &http2.Server{}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-quit
		slog.Info("Shutting down server...")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			slog.Error("Server forced to shutdown", "error", err)
			os.Exit(1)
		}
	}()

	slog.Info("Server starting", "port", port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("Failed to serve", "error", err)
		os.Exit(1)
	}

	stopPurge()
	<-purgeDone

	sqlDB, _ := database.DB()
	if sqlDB != nil {
		if err := sqlDB.Close(); err != nil {
			slog.Error("failed to close database connection", "error", err)
		}
	}
	slog.Info("Server stopped")
}

// registerAuthRoutes adds the plain HTTP auth endpoints: logout, the provider
// list, and the dev login when devLogin is set.
func registerAuthRoutes(mux *http.ServeMux, database *gorm.DB, siteOrigin, appEnv string, devLogin bool) {
	users := postgres.NewUserRepository(database)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(database),
		postgres.NewAccessTokenRepository(database), time.Now)
	dev := service.NewDevLoginService(users, postgres.NewIdentityRepository(database), time.Now)
	handler.NewAuthHTTPHandler(sessions, dev, handler.AuthHTTPConfig{
		SiteOrigin:   siteOrigin,
		SecureCookie: !isDevelopment(appEnv),
		DevLogin:     devLogin,
	}).Register(mux)
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
