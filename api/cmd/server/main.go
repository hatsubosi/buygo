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

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/discord"
	"github.com/hatsubosi/buygo/api/internal/adapter/handler"
	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/smtpmail"
	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/adapter/webpconv"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// mailWiring builds the sending loop and has the writes of group buys and
// events record notifications; with mail off it gives none of the three.
func mailWiring(cfg *settings.Settings, notifications *postgres.NotificationRepository) (*service.MailService, []service.GroupBuyOption, []service.EventOption, error) {
	if cfg.Mail == nil {
		return nil, nil, nil, nil
	}
	sender, err := smtpmail.New(*cfg.Mail)
	if err != nil {
		return nil, nil, nil, err
	}
	mailSvc, err := service.NewMailService(notifications, sender, time.Now, cfg.SiteOrigin, cfg.MailDailyLimit)
	if err != nil {
		return nil, nil, nil, err
	}
	return mailSvc, []service.GroupBuyOption{service.WithMail()}, []service.EventOption{service.WithEventMail()}, nil
}

// testSendLimiter allows one test message per group buy or event every 10
// seconds, counted in this process (NT-32).
func testSendLimiter(now func() time.Time) *memory.RateLimiter {
	return memory.NewRateLimiter(0.1, 1, now)
}

// channelWiring builds the Discord loop and has the writes of group buys and
// events record channel messages; with the feature off it gives none (NT-31).
func channelWiring(cfg *settings.Settings, notifications *postgres.NotificationRepository) (*service.ChannelService, []service.GroupBuyOption, []service.EventOption, error) {
	if !cfg.Discord {
		return nil, nil, nil, nil
	}
	svc, err := service.NewChannelService(notifications, discord.New(cfg.DiscordBase),
		testSendLimiter(time.Now), time.Now, cfg.SiteOrigin)
	if err != nil {
		return nil, nil, nil, err
	}
	return svc, []service.GroupBuyOption{service.WithDiscord(svc)}, []service.EventOption{service.WithEventDiscord(svc)}, nil
}

// deadlineWiring is the deadline scan: nil with neither mail nor channel
// messages, when there is nobody to tell.
func deadlineWiring(cfg *settings.Settings, notifications *postgres.NotificationRepository) *service.DeadlineService {
	if cfg.Mail == nil && !cfg.Discord {
		return nil
	}
	var opts []service.ScanOption
	if cfg.Mail != nil {
		opts = append(opts, service.ScanForLetters())
	}
	return service.NewDeadlineService(notifications, time.Now, cfg.Discord, opts...)
}

func main() {
	// 0. Setup structured logging
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	// 1. Load .env
	_ = godotenv.Load()

	cfg, err := loadSettings(os.Getenv)
	if err != nil {
		os.Exit(1)
	}
	port := cfg.Port
	appEnv := cfg.AppEnv
	siteOrigin := cfg.SiteOrigin
	defaultTimeZone := cfg.DefaultTimeZone
	contactURL := cfg.ContactURL
	devLogin := cfg.DevLogin
	cookieKey := cfg.CookieKey
	providers, providerOrder := cfg.Providers, cfg.ProviderOrder
	imageBase := cfg.ImageBase
	var imageStore image.Store
	if cfg.UploadsOn {
		imageStore = s3store.New(cfg.S3)
	}
	database, err := db.Connect(cfg.DB)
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

	// 5. Services. With mail off, no write records a mail notification.
	notifications := postgres.NewNotificationRepository(database)
	addressSvc := service.NewAddressService(notifications, time.Now, cfg.Mail != nil)
	gbOptions := []service.GroupBuyOption{service.WithImageStore(imageStore)}
	eventOptions := []service.EventOption{service.WithEventImageStore(imageStore), service.WithDefaultTimeZone(defaultTimeZone)}
	mailSvc, gbMail, eventMail, err := mailWiring(cfg, notifications)
	if err != nil {
		slog.Error("Failed to set up mail", "error", err)
		os.Exit(1)
	}
	gbOptions, eventOptions = append(gbOptions, gbMail...), append(eventOptions, eventMail...)
	channelSvc, gbChannels, eventChannels, err := channelWiring(cfg, notifications)
	if err != nil {
		slog.Error("Failed to set up the channel messages", "error", err)
		os.Exit(1)
	}
	gbOptions, eventOptions = append(gbOptions, gbChannels...), append(eventOptions, eventChannels...)
	deadlineSvc := deadlineWiring(cfg, notifications)
	sessionSvc := service.NewSessionService(userRepo, sessionRepo, accessTokenRepo, time.Now)
	userSvc := service.NewUserService(userRepo, identityRepo, accessTokenRepo,
		postgres.NewManagementRepository(database), postgres.NewUserAdminRepository(database), sessionSvc, time.Now)
	groupBuySvc := service.NewGroupBuyService(groupBuyRepo, time.Now, gbOptions...)
	eventSvc := service.NewEventService(eventRepo, time.Now, eventOptions...)
	uploadSvc := service.NewUploadService(imageStore, imageBase, webpconv.New(), groupBuyRepo,
		memory.NewWindowCounter(service.MaxUploadsPerDay, service.UploadWindow),
		postgres.NewImagePreviewRepository(database), time.Now)

	// 6. Handlers
	userHandler := handler.NewUserHandler(userSvc,
		handler.WithDefaultTimeZone(defaultTimeZone),
		handler.WithContactURL(contactURL),
		handler.WithAddresses(addressSvc),
		handler.WithHome(service.NewHomeService(groupBuySvc, eventSvc), imageBase),
		handler.WithAccounts(service.NewAccountService(postgres.NewAccountRepository(database), time.Now)),
		handler.WithAnnouncements(service.NewAnnouncementService(postgres.NewAnnouncementRepository(database), time.Now)))
	groupBuyHandler := handler.NewGroupBuyHandler(groupBuySvc, imageBase)
	eventHandler := handler.NewEventHandler(eventSvc, imageBase)
	uploadHandler := handler.NewUploadHandler(uploadSvc)

	// 7. Interceptors
	authInterceptor := interceptor.NewAuthInterceptor(sessionSvc, interceptor.Config{
		SiteOrigin:   siteOrigin,
		SecureCookie: !settings.IsDevelopment(appEnv),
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
	mux.Handle(path, uploadGate(func(w http.ResponseWriter, r *http.Request) (string, bool) {
		return authInterceptor.AdmitUser(w, r, uploadHandler.MayUpload)
	}, memory.NewSeats(maxUploadsPerUser), maxUploadsAtOnce, uploadWait, handler))

	registerAuthRoutes(mux, database, authConfig{
		SiteOrigin:    siteOrigin,
		AppEnv:        appEnv,
		DevLogin:      devLogin,
		CookieKey:     cookieKey,
		Providers:     providers,
		ProviderOrder: providerOrder,
	})

	registerPreviewRoutes(mux, database, cfg)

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
			if n, err := notifications.Purge(ctx, now); err != nil {
				if ctx.Err() == nil {
					slog.Error("Purging old notifications failed", "error", err)
				}
			} else {
				slog.Info("Purged old notifications", "count", n)
			}
		})
	}()

	// The mail loop, every minute, on its own so that a slow mail server holds
	// nothing else up (A-20). Several instances share the outbox safely.
	mailDone := make(chan struct{})
	go func() {
		defer close(mailDone)
		if mailSvc == nil {
			return
		}
		runPeriodic(purgeCtx, time.Minute, func(ctx context.Context) {
			n, err := mailSvc.SendDue(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("Sending mail failed", "error", err)
			}
			if n > 0 {
				slog.Info("Sent mail", "count", n)
			}
		})
	}()

	// The channel loop, every minute, on its own for the same reason (NT-27).
	channelDone := make(chan struct{})
	go func() {
		defer close(channelDone)
		if channelSvc == nil {
			return
		}
		runPeriodic(purgeCtx, time.Minute, func(ctx context.Context) {
			n, err := channelSvc.SendDue(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("Posting to channels failed", "error", err)
			}
			if n > 0 {
				slog.Info("Posted to channels", "count", n)
			}
		})
	}()

	// The deadline scan, every minute (NT-28).
	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		if deadlineSvc == nil {
			return
		}
		runPeriodic(purgeCtx, time.Minute, func(ctx context.Context) {
			n, err := deadlineSvc.Scan(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("Scanning deadlines failed", "error", err)
			}
			if n > 0 {
				slog.Info("Acted on deadlines", "count", n)
			}
		})
	}()

	// Bundles are settled every minute (A-23), whatever is configured to tell
	// people: what nobody claimed falls to the owner either way. Several
	// instances settle each bundle once.
	settleDone := make(chan struct{})
	go func() {
		defer close(settleDone)
		runPeriodic(purgeCtx, time.Minute, func(ctx context.Context) {
			n, err := groupBuySvc.SettleDue(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("Settling bundles failed", "error", err)
			}
			if n > 0 {
				slog.Info("Settled bundles", "count", n)
			}
		})
	}()

	// 11. Server with Graceful Shutdown. The site and the API share one
	// origin (A-13), so there is no CORS handler.
	rl := rateLimit(memory.NewRateLimiter(cfg.RateRPS, cfg.RateBurst, time.Now), cfg.TrustedProxy)
	srv := newHTTPServer(":"+port, h2c.NewHandler(rl(securityHeaders(mux)), &http2.Server{}))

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
	<-mailDone
	<-channelDone
	<-scanDone
	<-settleDone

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
	secure := !settings.IsDevelopment(cfg.AppEnv)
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
