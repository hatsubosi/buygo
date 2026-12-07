// Command seed fills an empty, migrated database with demo data. It runs one
// function per stage (seedUsers, then the legacy group-buy data until stage 2
// replaces it) and can be run again: every step reuses what it made before.
//
// Users come only from seedUsers, through the dev login service, so each one
// can be logged in with the fake login (A-13).
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/lib/pq"
	"github.com/shopspring/decimal"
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
	if err := run(context.Background(), database, siteOrigin(), os.Stdout); err != nil {
		log.Fatalf("seed failed: %v", err)
	}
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
	// Legacy group-buy, product, order and event rows, written straight to
	// the tables until stage 2 replaces them with seedGroupBuys.
	if err := seedLegacy(database, users.organizers[0], users.buyers[0], stdout); err != nil {
		return fmt.Errorf("seed legacy data: %w", err)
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

// rate returns a pointer to a product's exchange rate.
func rate(r string) *decimal.Decimal { d := decimal.RequireFromString(r); return &d }

// seedLegacy keeps the old demo group-buys, products, one order and one event.
// Since work item 2-1 the group buys have no pickup options and the products
// no quantity caps (both now live in other tables); 2-13 rewrites this part.
// organizer and buyer are the IDs of users made by seedUsers.
func seedLegacy(database *gorm.DB, organizer, buyer string, stdout io.Writer) error {
	// ── GroupBuys ────────────────────────────────────────────
	deadline := time.Now().Add(30 * 24 * time.Hour)

	groupBuys := []model.GroupBuy{
		{
			ID:             seedID("gb-1"),
			Title:          "日本零食団購",
			Description:    "精選日本零食，包含各種限定口味。費用以到貨時匯率結算。",
			Status:         "open",
			CreatorID:      organizer,
			ExchangeRate:   decimal.RequireFromString("0.22"),
			SourceCurrency: "JPY",
			RoundingMethod: "floor",
			RoundingDigit:  0,
			Deadline:       &deadline,
			// Work item 2-13 rewrites this seed; until then, the table defaults.
			PricingMode:        "per_item",
			PickupTiming:       "at_order",
			PaymentTiming:      "at_order",
			PaymentCashEnabled: true,
		},
		{
			ID:             seedID("gb-2"),
			Title:          "韓國泡麵特賣",
			Description:    "韓國直送各大品牌泡麵，數量有限。",
			Status:         "open",
			CreatorID:      organizer,
			ExchangeRate:   decimal.NewFromInt(1),
			SourceCurrency: "TWD",
			RoundingMethod: "floor",
			Deadline:       &deadline,
			// Work item 2-13 rewrites this seed; until then, the table defaults.
			PricingMode:        "per_item",
			PickupTiming:       "at_order",
			PaymentTiming:      "at_order",
			PaymentCashEnabled: true,
		},
	}
	for _, gb := range groupBuys {
		var existing model.GroupBuy
		if database.Where("id = ?", gb.ID).First(&existing).Error != nil {
			if err := database.Create(&gb).Error; err != nil {
				return fmt.Errorf("create groupBuy %s: %w", gb.ID, err)
			}
			fmt.Fprintf(stdout, "Created groupBuy: %s\n", gb.Title)
		} else {
			fmt.Fprintf(stdout, "GroupBuy already exists: %s\n", gb.Title)
		}
	}

	// ── Products ─────────────────────────────────────────────
	products := []model.Product{
		{
			ID:            seedID("p-1"),
			GroupBuyID:    seedID("gb-1"),
			Name:          "北海道白色戀人（白巧克力）",
			Description:   "北海道限定白巧克力夾心餅乾，12片裝",
			PriceOriginal: decimal.NewFromInt(1500), // JPY
			ExchangeRate:  rate("0.22"),
			PriceFinal:    330, // TWD
			Specs: []*model.ProductSpec{
				{ID: seedID("ps-1-1"), ProductID: seedID("p-1"), Name: "白巧克力 12片"},
				{ID: seedID("ps-1-2"), ProductID: seedID("p-1"), Name: "黑巧克力 12片"},
			},
		},
		{
			ID:            seedID("p-2"),
			GroupBuyID:    seedID("gb-1"),
			Name:          "東京香蕉蛋糕",
			Description:   "東京站限定香蕉夾心蛋糕，8個裝",
			PriceOriginal: decimal.NewFromInt(1200),
			ExchangeRate:  rate("0.22"),
			PriceFinal:    264,
		},
		{
			ID:            seedID("p-3"),
			GroupBuyID:    seedID("gb-2"),
			Name:          "農心辛拉麵（5包裝）",
			Description:   "韓國最受歡迎拉麵，辛辣口味",
			PriceOriginal: decimal.NewFromInt(0),
			ExchangeRate:  rate("1"),
			PriceFinal:    80,
		},
		{
			ID:            seedID("p-4"),
			GroupBuyID:    seedID("gb-2"),
			Name:          "三養火辣雞麵（5包裝）",
			Description:   "挑戰辣度！韓國超辣炒麵",
			PriceOriginal: decimal.NewFromInt(0),
			ExchangeRate:  rate("1"),
			PriceFinal:    95,
			Specs: []*model.ProductSpec{
				{ID: seedID("ps-4-1"), ProductID: seedID("p-4"), Name: "原味"},
				{ID: seedID("ps-4-2"), ProductID: seedID("p-4"), Name: "起司口味"},
				{ID: seedID("ps-4-3"), ProductID: seedID("p-4"), Name: "奶油口味"},
			},
		},
	}
	for _, p := range products {
		var existing model.Product
		if database.Where("id = ?", p.ID).First(&existing).Error != nil {
			if err := database.Create(&p).Error; err != nil {
				return fmt.Errorf("create product %s: %w", p.ID, err)
			}
			fmt.Fprintf(stdout, "Created product: %s\n", p.Name)
		} else {
			fmt.Fprintf(stdout, "Product already exists: %s\n", p.Name)
		}
	}

	// ── Sample Order (user1 on gb-1) ─────────────────────────
	var existingOrder model.Order
	if database.Where("id = ?", seedID("order-1")).First(&existingOrder).Error != nil {
		order := model.Order{
			ID:               seedID("order-1"),
			GroupBuyID:       seedID("gb-1"),
			UserID:           buyer,
			TotalAmount:      330,
			PaymentStatus:    1, // SUBMITTED
			ContactInfo:      "Line: @testuser",
			ShippingAddress:  "台北市大安區測試路1號",
			ShippingMethodID: nil,
			Items: []*model.OrderItem{
				{
					ID:          uuid.New().String(),
					OrderID:     seedID("order-1"),
					ProductID:   seedID("p-1"),
					SpecID:      ptr(seedID("ps-1-1")),
					Quantity:    1,
					ProductName: "北海道白色戀人（白巧克力）",
					SpecName:    "白巧克力 12片",
					Price:       330,
				},
			},
		}
		if err := database.Create(&order).Error; err != nil {
			return fmt.Errorf("create order: %w", err)
		}
		fmt.Fprintf(stdout, "Created sample order: %s\n", order.ID)
	} else {
		fmt.Fprintln(stdout, "Sample order already exists")
	}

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

func ptr(s string) *string { return &s }

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
