// Command seed fills an empty, migrated database with demo data. It runs one
// function per stage (seedUsers, seedGroupBuys, then the legacy event data
// until stage 5 replaces it) and can be run again: every step reuses what it
// made before.
//
// Users come only from seedUsers, through the dev login service, so each one
// can be logged in with the fake login (A-13).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/lib/pq"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	_ = godotenv.Load()

	reset := flag.Bool("reset", false, "empty every data table first (only with APP_ENV=development)")
	flag.Parse()
	if *reset {
		if err := checkResetAllowed(os.Getenv("APP_ENV")); err != nil {
			log.Fatal(err)
		}
	}

	password := os.Getenv("DB_PASSWORD")
	if password == "" {
		log.Fatal("DB_PASSWORD is not set; set it in the environment or in .env")
	}
	logLevel, err := db.LogLevelFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	database, err := db.Connect(db.Config{
		Host:     envOrDefault("DB_HOST", "localhost"),
		Port:     envOrDefault("DB_PORT", "5432"),
		User:     envOrDefault("DB_USER", "buygo"),
		Password: password,
		LogLevel: logLevel,
		DBName:   envOrDefault("DB_NAME", "buygo"),
		SSLMode:  envOrDefault("DB_SSLMODE", "disable"),
	})
	if err != nil {
		log.Fatalf("Failed to connect: %v", err)
	}
	// Tables must already exist: run `go run ./cmd/migrate up` first.
	if *reset {
		if err := resetData(database); err != nil {
			log.Fatalf("reset failed: %v", err)
		}
		fmt.Println("Emptied every data table.")
	}
	if err := run(context.Background(), database, siteOrigin(), os.Stdout); err != nil {
		log.Fatalf("seed failed: %v", err)
	}
}

// checkResetAllowed refuses -reset unless APP_ENV is development.
func checkResetAllowed(appEnv string) error {
	if appEnv != "development" {
		return errors.New("seed -reset deletes all data and is only allowed with APP_ENV=development")
	}
	return nil
}

// resetData empties every table except goose's bookkeeping table, so the
// schema and the migration history stay.
func resetData(database *gorm.DB) error {
	var tables []string
	if err := database.Raw(`SELECT tablename FROM pg_tables
		WHERE schemaname = current_schema() AND tablename <> 'goose_db_version'
		ORDER BY tablename`).Scan(&tables).Error; err != nil {
		return err
	}
	if len(tables) == 0 {
		return nil
	}
	quoted := make([]string, len(tables))
	for i, t := range tables {
		quoted[i] = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
	}
	return database.Exec("TRUNCATE TABLE " + strings.Join(quoted, ", ") + " RESTART IDENTITY CASCADE").Error
}

// siteOrigin is where the browser reaches the site: BUYGO_SITE_ORIGIN, else
// the server's development default (cmd/server siteOriginFromEnv).
func siteOrigin() string {
	if v := os.Getenv("BUYGO_SITE_ORIGIN"); v != "" {
		return v
	}
	return "http://localhost:" + envOrDefault("PORT", "8080")
}

// run seeds database stage by stage and prints how to log in as each user.
func run(ctx context.Context, database *gorm.DB, origin string, stdout io.Writer) error {
	users, err := seedUsers(ctx, database, origin, stdout)
	if err != nil {
		return fmt.Errorf("seed users: %w", err)
	}
	if err := seedGroupBuys(ctx, database, users, stdout); err != nil {
		return fmt.Errorf("seed group buys: %w", err)
	}
	// Event rows are written straight to the tables until stage 5.
	if err := seedEvents(database, users.organizers[0], stdout); err != nil {
		return fmt.Errorf("seed events: %w", err)
	}
	_, err = fmt.Fprintln(stdout, "Seed completed.")
	return err
}

type seededUsers struct {
	admin      string
	organizers []string
	buyers     []string
}

type devUser struct {
	name string
	role user.Role
}

// seedUsers makes 1 sysadmin, 2 organizers and 5 users through the dev login
// service, and prints their login URLs. The URL carries the role because the
// dev login sets the role on every call.
func seedUsers(ctx context.Context, database *gorm.DB, origin string, stdout io.Writer) (*seededUsers, error) {
	dev := service.NewDevLoginService(postgres.NewUserRepository(database), postgres.NewIdentityRepository(database), time.Now)
	plan := []devUser{
		{"admin", user.RoleSysAdmin},
		{"organizer1", user.RoleOrganizer},
		{"organizer2", user.RoleOrganizer},
		{"user1", user.RoleUser},
		{"user2", user.RoleUser},
		{"user3", user.RoleUser},
		{"user4", user.RoleUser},
		{"user5", user.RoleUser},
	}
	out := &seededUsers{}
	fmt.Fprintln(stdout, "Users (log in with the fake login):")
	for _, p := range plan {
		u, err := dev.Login(ctx, p.name, p.role)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.name, err)
		}
		switch p.role {
		case user.RoleSysAdmin:
			out.admin = u.ID
		case user.RoleOrganizer:
			out.organizers = append(out.organizers, u.ID)
		default:
			out.buyers = append(out.buyers, u.ID)
		}
		fmt.Fprintf(stdout, "  %-10s %-9s %s/auth/dev/login?name=%s&role=%s\n", p.name, p.role, origin, p.name, p.role)
	}
	fmt.Fprintln(stdout, "The server needs APP_ENV=development and BUYGO_DEV_LOGIN=true for these URLs to work.")
	return out, nil
}

// seedEvents keeps the one demo event, written straight to the tables until
// stage 5 replaces the legacy event code. organizer is the ID of a user made
// by seedUsers.
func seedEvents(database *gorm.DB, organizer string, stdout io.Writer) error {
	// ── Events ───────────────────────────────────────────────
	eventStart := time.Now().Add(7 * 24 * time.Hour)
	eventEnd := time.Now().Add(10 * 24 * time.Hour)
	regDeadline := time.Now().Add(5 * 24 * time.Hour)

	var existingEvent model.Event
	if database.Where("id = ?", seedID("ev-1")).First(&existingEvent).Error != nil {
		event := model.Event{
			ID:                   seedID("ev-1"),
			Title:                "歡迎聚餐 2026 春季",
			Description:          "春季員工聚餐，請大家準時出席！套餐選項請提早確認。",
			StartTime:            eventStart,
			EndTime:              eventEnd,
			RegistrationDeadline: regDeadline,
			Location:             "台北市信義區 ATT 4 Fun B1 餐廳",
			Status:               1, // Open
			CreatorID:            organizer,
			PaymentMethods:       pq.StringArray{"bank_transfer", "line_pay"},
			AllowException:       true,
			Items: []*model.EventItem{
				{
					ID:              seedID("ei-1-1"),
					EventID:         seedID("ev-1"),
					Name:            "全餐（主食 + 甜點 + 飲料）",
					Price:           880,
					MinParticipants: 5,
					MaxParticipants: 30,
					AllowMultiple:   false,
				},
				{
					ID:              seedID("ei-1-2"),
					EventID:         seedID("ev-1"),
					Name:            "素食套餐",
					Price:           820,
					MinParticipants: 1,
					MaxParticipants: 10,
					AllowMultiple:   false,
				},
			},
			Discounts: []*model.DiscountRule{
				{
					ID:               uuid.New().String(),
					EventID:          seedID("ev-1"),
					MinQuantity:      10,
					MinDistinctItems: 0,
					DiscountAmount:   500,
				},
			},
		}
		if err := database.Create(&event).Error; err != nil {
			return fmt.Errorf("create event: %w", err)
		}
		fmt.Fprintf(stdout, "Created event: %s\n", event.Title)
	} else {
		fmt.Fprintln(stdout, "Event already exists")
	}
	return nil
}

// seedID returns a fixed uuid for a seed row's name, so running the seed again
// finds the rows it created before instead of adding copies.
func seedID(name string) string {
	return uuid.NewSHA1(seedNamespace, []byte(name)).String()
}

var seedNamespace = uuid.MustParse("3d6f2a1e-8b4c-4f0d-a7e2-9c1b5d3e7f20")

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
