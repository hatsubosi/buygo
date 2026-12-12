package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// announcementInputs are a pinned and a plain announcement the home page
// shows, and one that starts in a week, which only /admin/announcements lists.
func announcementInputs(now time.Time) []service.AnnouncementInput {
	return []service.AnnouncementInput{
		{
			Title:    "歡迎使用 BuyGo",
			Body:     "想跟團請從首頁的團購開始。\n第一次下單前，請先看過團購須知。",
			Pinned:   true,
			StartsAt: now.Add(-48 * time.Hour),
		},
		{
			Title:    "回報付款請填末五碼",
			Body:     "轉帳後到訂單頁回報付款，主辦人確認後狀態會更新。",
			StartsAt: now.Add(-24 * time.Hour),
		},
		{
			Title:    "系統維護預告",
			Body:     "維護期間網站會暫時無法使用。",
			StartsAt: now.Add(7 * 24 * time.Hour),
		},
	}
}

// seedAnnouncements makes each announcement as the sysadmin unless there is
// already one with its title.
func seedAnnouncements(ctx context.Context, database *gorm.DB, users *seededUsers, stdout io.Writer) error {
	announcements := service.NewAnnouncementService(postgres.NewAnnouncementRepository(database), time.Now)
	admin := auth.NewContext(ctx, auth.Identity{UserID: users.admin, Role: user.RoleSysAdmin})
	for _, in := range announcementInputs(time.Now()) {
		var have int64
		if err := database.WithContext(ctx).Table("announcements").Where("title = ?", in.Title).Count(&have).Error; err != nil {
			return err
		}
		if have > 0 {
			continue
		}
		if _, err := announcements.Create(admin, in); err != nil {
			return fmt.Errorf("announcement %s: %w", in.Title, err)
		}
		if _, err := fmt.Fprintln(stdout, "Created announcement:", in.Title); err != nil {
			return err
		}
	}
	return nil
}
