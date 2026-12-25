package main

import (
	"net/http"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/handler"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// registerPreviewRoutes adds GET /preview/{kind}/{id}, what the reverse proxy
// asks before it sends a shared page. No interceptor is in front of it.
func registerPreviewRoutes(mux *http.ServeMux, database *gorm.DB, cfg *settings.Settings) {
	now := time.Now
	handler.NewPreviewHTTPHandler(service.NewPreviewService(
		service.NewGroupBuyService(postgres.NewGroupBuyRepository(database), now),
		service.NewEventService(postgres.NewEventRepository(database), now),
		postgres.NewImagePreviewRepository(database),
		cfg.ImageBase, cfg.SiteOrigin, cfg.DefaultTimeZone,
	)).Register(mux)
}
