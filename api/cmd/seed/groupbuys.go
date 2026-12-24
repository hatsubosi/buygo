package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// Titles are the key that makes the group buys safe to seed again: a group
// buy is made only when its creator has none with that title.
const (
	openGroupBuyTitle   = "日本零食團購"
	draftGroupBuyTitle  = "韓國泡麵特賣（草稿）"
	closedGroupBuyTitle = "冬季東京藥妝（已截止）"
)

func intp(n int) *int { return &n }

// seedGroupBuys makes the group-buy data through the same services the API
// uses, acting as the seeded users: two rate templates and two spec
// templates (by the sysadmin), then an open, a draft and a closed group buy
// of organizer1, and a second open one with a bundle product (seedBundles).
// The first open one has six products and a manager, user1, who is on
// organizer1's favourite-manager list, and three orders (seedOrders).
func seedGroupBuys(ctx context.Context, database *gorm.DB, users *seededUsers, stdout io.Writer) error {
	// The group buys read a day ago, so they predate the orders seedOrders
	// staggers over the last few hours.
	dayAgo := func() time.Time { return time.Now().Add(-24 * time.Hour) }
	groupBuys := service.NewGroupBuyService(postgres.NewGroupBuyRepository(database), dayAgo)
	accounts := service.NewUserService(
		postgres.NewUserRepository(database), postgres.NewIdentityRepository(database),
		postgres.NewAccessTokenRepository(database), postgres.NewManagementRepository(database),
		postgres.NewUserAdminRepository(database), nil, time.Now)
	as := func(id string, role user.Role) context.Context {
		return auth.NewContext(ctx, auth.Identity{UserID: id, Role: role})
	}
	admin := as(users.admin, user.RoleSysAdmin)
	organizer := as(users.organizers[0], user.RoleOrganizer)

	if err := seedTemplates(admin, groupBuys, stdout); err != nil {
		return err
	}

	open, created, err := ensureGroupBuy(organizer, database, groupBuys, users.organizers[0], openGroupBuyInput(), openProducts(), stdout)
	if err != nil {
		return err
	}
	if created {
		if _, err := groupBuys.UpdateGroupBuyStatus(organizer, open, groupbuy.GroupBuyStatusActive, nil, false); err != nil {
			return fmt.Errorf("open %s: %w", openGroupBuyTitle, err)
		}
	}
	if _, created, err = ensureGroupBuy(organizer, database, groupBuys, users.organizers[0], draftGroupBuyInput(), draftProducts(), stdout); err != nil {
		return err
	}
	closed, created, err := ensureGroupBuy(organizer, database, groupBuys, users.organizers[0], closedGroupBuyInput(), closedProducts(), stdout)
	if err != nil {
		return err
	}
	if created {
		// A group buy is opened first (a draft cannot be closed), then closed.
		for _, to := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded} {
			if _, err := groupBuys.UpdateGroupBuyStatus(organizer, closed, to, nil, false); err != nil {
				return fmt.Errorf("move %s to status %d: %w", closedGroupBuyTitle, to, err)
			}
		}
	}

	if err := seedManager(organizer, as(users.buyers[0], user.RoleUser), database, groupBuys, accounts, open, users.buyers[0], stdout); err != nil {
		return err
	}
	if err := seedOrders(ctx, database, users, open, stdout); err != nil {
		return err
	}
	if err := seedFulfillment(ctx, database, users, open, stdout); err != nil {
		return err
	}
	return seedBundles(ctx, database, users, stdout)
}

// seedManager makes user1 a manager of the open group buy through an invite,
// as in the real flow, and puts them on the creator's favourite list.
func seedManager(organizer, manager context.Context, database *gorm.DB, groupBuys *service.GroupBuyService, accounts *service.UserService, groupBuyID, managerID string, stdout io.Writer) error {
	var n int64
	if err := database.Raw(`SELECT count(*) FROM group_buy_managers WHERE group_buy_id = ? AND user_id = ?`, groupBuyID, managerID).Scan(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		_, token, err := groupBuys.CreateManagerInvite(organizer, groupBuyID, nil)
		if err != nil {
			return fmt.Errorf("create invite: %w", err)
		}
		if _, err := accounts.AcceptManagerInvite(manager, token); err != nil {
			return fmt.Errorf("accept invite: %w", err)
		}
		fmt.Fprintln(stdout, "Made user1 a manager of", openGroupBuyTitle)
	}
	// Adding to the list twice is not an error.
	if err := accounts.AddFavoriteManager(organizer, managerID); err != nil {
		return fmt.Errorf("favourite manager: %w", err)
	}
	return nil
}

// allPages reads a paged list to the end, 200 rows at a time, so the seed sees
// every row and not only the first page.
func allPages[T any](read func(limit, offset int) ([]T, int, error)) ([]T, error) {
	var all []T
	for {
		page, total, err := read(200, len(all))
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) == 0 || len(all) >= total {
			return all, nil
		}
	}
}

func seedTemplates(admin context.Context, groupBuys *service.GroupBuyService, stdout io.Writer) error {
	rates, err := allPages(func(limit, offset int) ([]*groupbuy.RateRoundingTemplate, int, error) {
		return groupBuys.ListRateRoundingTemplates(admin, limit, offset)
	})
	if err != nil {
		return err
	}
	haveRate := map[string]bool{}
	for _, t := range rates {
		haveRate[t.Name] = true
	}
	for _, in := range []service.RateRoundingTemplateInput{
		{Name: "日幣（無條件捨去到個位）", SourceCurrency: "JPY", ExchangeRate: "0.22", Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor}},
		{Name: "韓元（無條件進位到十位）", SourceCurrency: "KRW", ExchangeRate: "0.024", Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}},
	} {
		if haveRate[in.Name] {
			continue
		}
		if _, err := groupBuys.CreateRateRoundingTemplate(admin, in); err != nil {
			return fmt.Errorf("rate template %s: %w", in.Name, err)
		}
		fmt.Fprintln(stdout, "Created rate template:", in.Name)
	}

	specs, err := allPages(func(limit, offset int) ([]*groupbuy.SpecTemplate, int, error) {
		return groupBuys.ListSpecTemplates(admin, limit, offset)
	})
	if err != nil {
		return err
	}
	haveSpec := map[string]bool{}
	for _, t := range specs {
		haveSpec[t.Name] = true
	}
	for _, in := range []service.SpecTemplateInput{
		{Name: "衣物尺寸", SpecNames: []string{"S", "M", "L", "XL"}},
		{Name: "口味", SpecNames: []string{"原味", "起司", "奶油"}},
	} {
		if haveSpec[in.Name] {
			continue
		}
		if _, err := groupBuys.CreateSpecTemplate(admin, in); err != nil {
			return fmt.Errorf("spec template %s: %w", in.Name, err)
		}
		fmt.Fprintln(stdout, "Created spec template:", in.Name)
	}
	return nil
}

// ensureGroupBuy returns the ID of the creator's group buy with the title,
// making it with its products (still a draft) when there is none.
func ensureGroupBuy(ctx context.Context, database *gorm.DB, groupBuys *service.GroupBuyService, creatorID string, in service.GroupBuySettingsInput, products []service.ProductInput, stdout io.Writer) (string, bool, error) {
	var id string
	err := database.Raw(`SELECT id FROM group_buys WHERE creator_id = ? AND title = ?`, creatorID, in.Title).Row().Scan(&id)
	switch {
	case err == nil:
		fmt.Fprintln(stdout, "GroupBuy already exists:", in.Title)
		return id, false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return "", false, err
	}
	view, err := groupBuys.CreateGroupBuy(ctx, in)
	if err != nil {
		return "", false, fmt.Errorf("create %s: %w", in.Title, err)
	}
	if len(products) > 0 {
		if _, err := groupBuys.BatchAddProducts(ctx, view.GroupBuy.ID, products, false); err != nil {
			return "", false, fmt.Errorf("products of %s: %w", in.Title, err)
		}
	}
	fmt.Fprintln(stdout, "Created groupBuy:", in.Title)
	return view.GroupBuy.ID, true, nil
}

func deadlineIn(days int) *time.Time {
	t := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	return &t
}

func openGroupBuyInput() service.GroupBuySettingsInput {
	return service.GroupBuySettingsInput{
		Title:          openGroupBuyTitle,
		Description:    "精選日本零食與藥妝，費用以到貨時匯率結算。",
		Deadline:       deadlineIn(30),
		SourceCurrency: "JPY",
		ExchangeRate:   "0.22",
		Rounding:       &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor},
		Payment:        &service.PaymentSettingsInput{CashEnabled: true, TransferEnabled: true, TransferInstructions: "玉山銀行（808） 戶名 小安"},
		PickupOptions: []service.PickupOptionInput{
			{Type: groupbuy.PickupTypeSelf, Fee: 0, Note: "面交（限雙北）"},
			{Type: groupbuy.PickupTypeStore, Fee: 60},
		},
		OrganizerContacts: []organizer.Contact{
			{Label: "小安", Platform: "line", Handle: "an_buygo"},
			{Label: "客服", Platform: "discord", Handle: "buygo_help"},
		},
		OrganizerVisibility: organizer.Everyone,
	}
}

func draftGroupBuyInput() service.GroupBuySettingsInput {
	return service.GroupBuySettingsInput{
		Title:          draftGroupBuyTitle,
		Description:    "還在整理商品，尚未開放。",
		SourceCurrency: "KRW",
		ExchangeRate:   "0.024",
		Rounding:       &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1},
		Payment:        &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions:  []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf}},
	}
}

func closedGroupBuyInput() service.GroupBuySettingsInput {
	return service.GroupBuySettingsInput{
		Title:          closedGroupBuyTitle,
		Description:    "已經截止收單的團購。",
		Deadline:       deadlineIn(1),
		SourceCurrency: "JPY",
		ExchangeRate:   "0.22",
		Rounding:       &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
		Payment:        &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions:  []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf}},
	}
}

// openProducts are six products: 白色戀人 and 杯麵禮盒 have named specs (one
// of them capped, one of 杯麵禮盒's with its own price, PR-13), 保養面膜 has
// no variants but caps its default spec.
func openProducts() []service.ProductInput {
	return []service.ProductInput{
		{Name: "北海道白色戀人", Description: "白巧克力夾心餅乾，12 片裝", PriceOriginal: "1500", Specs: []service.SpecInput{
			{Name: "白巧克力"}, {Name: "黑巧克力", MaxQuantity: intp(20)},
		}},
		{Name: "東京香蕉蛋糕", Description: "東京站限定，8 個裝", PriceOriginal: "1200"},
		{Name: "合味道杯麵禮盒", PriceOriginal: "980", Specs: []service.SpecInput{
			{Name: "海鮮"}, {Name: "咖哩"}, {Name: "原味"}, {Name: "綜合 6 入", PriceOriginal: "1680"},
		}},
		{Name: "保養面膜 30 片", PriceOriginal: "2200", Specs: []service.SpecInput{{MaxQuantity: intp(5)}}},
		{Name: "蒸氣眼罩", PriceOriginal: "480"},
		{Name: "抹茶巧克力", PriceOriginal: "650"},
	}
}

func draftProducts() []service.ProductInput {
	return []service.ProductInput{{Name: "辛拉麵（5 包裝）", PriceOriginal: "3300"}}
}

func closedProducts() []service.ProductInput {
	return []service.ProductInput{{Name: "眼藥水", PriceOriginal: "800"}, {Name: "OK 繃", PriceOriginal: "350"}}
}
