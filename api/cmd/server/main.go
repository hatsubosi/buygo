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
	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/adapter/webpconv"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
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

	defaultTimeZone, err := defaultTimeZoneFromEnv(os.Getenv("BUYGO_DEFAULT_TIME_ZONE"))
	if err != nil {
		slog.Error("Invalid default time zone", "error", err)
		os.Exit(1)
	}

	contactURL, err := contactURLFromEnv(appEnv, os.Getenv("BUYGO_CONTACT_URL"))
	if err != nil {
		slog.Error("Invalid contact address", "error", err)
		os.Exit(1)
	}

	devLogin, err := devLoginFromEnv(appEnv, os.Getenv("BUYGO_DEV_LOGIN"))
	if err != nil {
		slog.Error("Invalid dev login configuration", "error", err)
		os.Exit(1)
	}

	cookieKey, err := cookieKeyFromEnv(appEnv, os.Getenv("BUYGO_COOKIE_KEY"))
	if err != nil {
		slog.Error("Invalid cookie key", "error", err)
		os.Exit(1)
	}
	if os.Getenv("BUYGO_COOKIE_KEY") == "" {
		slog.Warn("BUYGO_COOKIE_KEY is not set; using a random key, so logins in progress fail after a restart")
	}

	providers, providerOrder, err := providersFromEnv(os.Getenv)
	if err != nil {
		slog.Error("Invalid login provider configuration", "error", err)
		os.Exit(1)
	}

	s3Config, imageBase, uploadsOn, err := imageStorageFromEnv(appEnv, os.Getenv)
	if err != nil {
		slog.Error("Invalid image storage configuration", "error", err)
		os.Exit(1)
	}
	var imageStore image.Store
	if uploadsOn {
		imageStore = s3store.New(s3Config)
	} else {
		slog.Warn("Image uploads are disabled: set every BUYGO_S3_* setting and BUYGO_IMAGE_PUBLIC_BASE_URL to enable them")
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

	dbConfig.MaxOpenConns, err = db.MaxOpenConnsFromEnv()
	if err != nil {
		slog.Error("Invalid database pool configuration", "error", err)
		os.Exit(1)
	}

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
	identityRepo := postgres.NewIdentityRepository(database)
	groupBuyRepo := postgres.NewGroupBuyRepository(database)
	eventRepo := postgres.NewEventRepository(database)

	// 5. Services
	sessionSvc := service.NewSessionService(userRepo, sessionRepo, accessTokenRepo, time.Now)
	userSvc := service.NewUserService(userRepo, identityRepo, accessTokenRepo,
		postgres.NewManagementRepository(database), postgres.NewUserAdminRepository(database), sessionSvc, time.Now)
	groupBuySvc := service.NewGroupBuyService(groupBuyRepo, time.Now, service.WithImageStore(imageStore))
	eventSvc := service.NewEventService(eventRepo, time.Now, service.WithEventImageStore(imageStore), service.WithDefaultTimeZone(defaultTimeZone))
	uploadSvc := service.NewUploadService(imageStore, imageBase, webpconv.New(), groupBuyRepo,
		memory.NewWindowCounter(service.MaxUploadsPerDay, service.UploadWindow), time.Now)

	// 6. Handlers
	userHandler := handler.NewUserHandler(userSvc,
		handler.WithDefaultTimeZone(defaultTimeZone),
		handler.WithContactURL(contactURL),
		handler.WithHome(service.NewHomeService(groupBuySvc, eventSvc), imageBase),
		handler.WithAccounts(service.NewAccountService(postgres.NewAccountRepository(database), time.Now)),
		handler.WithAnnouncements(service.NewAnnouncementService(postgres.NewAnnouncementRepository(database), time.Now)))
	groupBuyHandler := handler.NewGroupBuyHandler(groupBuySvc, imageBase)
	eventHandler := handler.NewEventHandler(eventSvc, imageBase)
	uploadHandler := handler.NewUploadHandler(uploadSvc)

	// 7. Interceptors
	authInterceptor := interceptor.NewAuthInterceptor(sessionSvc, interceptor.Config{
		SiteOrigin:   siteOrigin,
		SecureCookie: !isDevelopment(appEnv),
	})

	errorLog := interceptor.NewErrorLog() // first: it sees every error (A-17)

	// 8. Router
	mux := http.NewServeMux()

	path, handler := buygov1connect.NewUserServiceHandler(userHandler,
		connectHandlerOptions(errorLog, authInterceptor.NewUnaryInterceptor())...)
	mux.Handle(path, handler)

	path, handler = buygov1connect.NewGroupBuyServiceHandler(groupBuyHandler,
		connectHandlerOptions(errorLog, authInterceptor.NewUnaryInterceptor())...)
	mux.Handle(path, handler)

	path, handler = buygov1connect.NewEventServiceHandler(eventHandler,
		connectHandlerOptions(errorLog, authInterceptor.NewUnaryInterceptor())...)
	mux.Handle(path, handler)

	path, handler = buygov1connect.NewUploadServiceHandler(uploadHandler,
		handlerOptions(maxUploadRequestBytes, errorLog, authInterceptor.NewUnaryInterceptor())...)
	mux.Handle(path, uploadGate(func(w http.ResponseWriter, r *http.Request) bool {
		return authInterceptor.Admit(w, r, uploadHandler.MayUpload)
	}, maxUploadsAtOnce, uploadWait, handler))

	registerAuthRoutes(mux, database, authConfig{
		SiteOrigin:    siteOrigin,
		AppEnv:        appEnv,
		DevLogin:      devLogin,
		CookieKey:     cookieKey,
		Providers:     providers,
		ProviderOrder: providerOrder,
	})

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

	// 10. Expired sessions and invites, and the personal data of what was
	// archived 90 days ago, are purged at startup and then every 24 hours.
	// Every API instance does it; several at the same time is fine.
	purgeCtx, stopPurge := context.WithCancel(context.Background())
	purgeDone := make(chan struct{})
	go func() {
		defer close(purgeDone)
		runPeriodic(purgeCtx, 24*time.Hour, func(ctx context.Context) {
			now := time.Now()
			if n, err := sessionSvc.PurgeExpired(ctx, now); err != nil {
				if ctx.Err() == nil {
					slog.Error("Purging expired sessions failed", "error", err)
				}
			} else {
				slog.Info("Purged expired sessions", "count", n)
			}
			if n, err := groupBuySvc.PurgeExpiredInvites(ctx, now); err != nil {
				if ctx.Err() == nil {
					slog.Error("Purging expired invites failed", "error", err)
				}
			} else {
				slog.Info("Purged expired invites", "count", n)
			}
			n, err := groupBuySvc.ClearArchivedPersonalData(ctx, now)
			if err != nil && ctx.Err() == nil {
				slog.Error("Clearing archived personal data failed", "error", err)
			}
			slog.Info("Cleared archived personal data", "count", n)
		})
	}()

	// 11. Server with Graceful Shutdown. The site and the API share one
	// origin (A-13), so there is no CORS handler.
	rps, burst := rateLimitFromEnv()
	rl := rateLimit(memory.NewRateLimiter(rps, burst, time.Now), os.Getenv("BUYGO_TRUSTED_PROXY") == "true")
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

// authConfig is what the plain HTTP auth endpoints need from the environment.
type authConfig struct {
	SiteOrigin string
	AppEnv     string
	DevLogin   bool
	CookieKey  []byte
	// Providers are the enabled login providers; ProviderOrder lists them
	// for GET /auth/providers.
	Providers     map[user.Provider]oauth.Provider
	ProviderOrder []string
}

// registerAuthRoutes adds the plain HTTP auth endpoints: logout, the provider
// list, the dev login when enabled, and start/link/callback per provider.
func registerAuthRoutes(mux *http.ServeMux, database *gorm.DB, cfg authConfig) {
	users := postgres.NewUserRepository(database)
	identities := postgres.NewIdentityRepository(database)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(database),
		postgres.NewAccessTokenRepository(database), time.Now)
	secure := !isDevelopment(cfg.AppEnv)
	handler.NewAuthHTTPHandler(sessions, service.NewDevLoginService(users, identities, time.Now), handler.AuthHTTPConfig{
		SiteOrigin:   cfg.SiteOrigin,
		SecureCookie: secure,
		DevLogin:     cfg.DevLogin,
		Providers:    cfg.ProviderOrder,
	}).Register(mux)
	handler.NewOAuthHTTPHandler(sessions, service.NewIdentityLoginService(users, identities, time.Now), handler.OAuthHTTPConfig{
		SiteOrigin:   cfg.SiteOrigin,
		SecureCookie: secure,
		CookieKey:    cfg.CookieKey,
		Providers:    cfg.Providers,
		Now:          time.Now,
	}).Register(mux)
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
