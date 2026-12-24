package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

const (
	bundleGroupBuyTitle = "公仔盒玩團"
	bundleProductName   = "貓咪公仔盒（全 12 款）"
	// seedBundleID is the key that makes the opened bundle safe to seed again.
	seedBundleID = "0f7c2a4e-5b1d-4c8e-9a36-2d8b6e4f1a90"
)

// bundlePieces are the twelve sub-items, one of each in a box; their prices
// add up to the price of one box (BD-02).
var bundlePieces = []string{"A 款", "B 款", "C 款", "D 款", "E 款", "F 款", "G 款", "H 款", "I 款", "J 款", "K 款", "L 款"}

func bundleGroupBuyInput() service.GroupBuySettingsInput {
	return service.GroupBuySettingsInput{
		Title:          bundleGroupBuyTitle,
		Description:    "整盒買比較便宜，大家分著認領。",
		Deadline:       deadlineIn(30),
		SourceCurrency: "JPY",
		ExchangeRate:   "0.22",
		Rounding:       &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor},
		Payment:        &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions:  []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf}},
		PickupTiming:   groupbuy.PickupTimingAtArrival,
	}
}

func bundleProduct() service.ProductInput {
	specs := make([]service.SpecInput, len(bundlePieces))
	for i, name := range bundlePieces {
		specs[i] = service.SpecInput{Name: name, PriceOriginal: "1000", BundleQuantity: intp(1)}
	}
	return service.ProductInput{
		Name: bundleProductName, PriceOriginal: "12000", Specs: specs,
		Bundle: &service.BundleInput{Opening: groupbuy.BundleOpeningMembers, MaxBundles: 3},
	}
}

// seedBundleClaim is one member's claims in the seeded bundle, hoursAgo hours
// before the seed ran. The first one opens it and owns it.
type seedBundleClaim struct {
	buyer    int // index into seededUsers.buyers
	hoursAgo int
	pieces   []string
}

func bundleClaims() []seedBundleClaim {
	return []seedBundleClaim{
		{buyer: 1, hoursAgo: 6, pieces: []string{"A 款", "B 款", "C 款"}},
		{buyer: 2, hoursAgo: 5, pieces: []string{"D 款", "E 款"}},
		{buyer: 3, hoursAgo: 4, pieces: []string{"F 款", "G 款"}},
	}
}

// seedBundles makes a second open group buy of organizer1 with one bundle
// product and one opened bundle of it, 7 of its 12 pieces claimed by user2
// (the owner), user3 and user4. A member's claims are saved only when they
// have no order in the group buy, so seeding again adds nothing.
func seedBundles(ctx context.Context, database *gorm.DB, users *seededUsers, stdout io.Writer) error {
	// Older than the other group buys, which therefore stay ahead of it in lists.
	twoDaysAgo := func() time.Time { return time.Now().Add(-48 * time.Hour) }
	repo := postgres.NewGroupBuyRepository(database)
	groupBuys := service.NewGroupBuyService(repo, twoDaysAgo)
	organizer := auth.NewContext(ctx, auth.Identity{UserID: users.organizers[0], Role: user.RoleOrganizer})
	id, created, err := ensureGroupBuy(organizer, database, groupBuys, users.organizers[0], bundleGroupBuyInput(), nil, stdout)
	if err != nil {
		return err
	}
	if created {
		// A bundle product is added one at a time: a batch refuses it.
		if _, err := groupBuys.AddProduct(organizer, id, bundleProduct()); err != nil {
			return fmt.Errorf("product %s: %w", bundleProductName, err)
		}
		if _, err := groupBuys.UpdateGroupBuyStatus(organizer, id, groupbuy.GroupBuyStatusActive, nil, false); err != nil {
			return fmt.Errorf("open %s: %w", bundleGroupBuyTitle, err)
		}
	}

	var productID string
	if err := database.Raw(`SELECT id FROM products WHERE group_buy_id = ? AND name = ?`, id, bundleProductName).Row().Scan(&productID); err != nil {
		return fmt.Errorf("product %s: %w", bundleProductName, err)
	}
	for i, claim := range bundleClaims() {
		buyerID := users.buyers[claim.buyer]
		var found int64
		if err := database.Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ? AND user_id = ?`, id, buyerID).Scan(&found).Error; err != nil {
			return err
		}
		if found > 0 {
			continue
		}
		var pieces []service.DesiredQuantity
		for _, name := range claim.pieces {
			var specID string
			if err := database.Raw(`SELECT id FROM product_specs WHERE product_id = ? AND name = ?`, productID, name).Row().Scan(&specID); err != nil {
				return fmt.Errorf("sub-item %s: %w", name, err)
			}
			pieces = append(pieces, service.DesiredQuantity{SpecID: specID, Quantity: 1})
		}
		in := service.SaveMyOrderInput{
			GroupBuyID: id,
			Contact:    service.ContactInput{Platform: "line", Handle: fmt.Sprintf("user%d-line", claim.buyer+1)},
		}
		if i == 0 {
			in.OpenBundles = []service.NewBundle{{ID: seedBundleID, ProductID: productID, Pieces: pieces}}
		} else {
			for _, p := range pieces {
				p.BundleID = seedBundleID
				in.Items = append(in.Items, p)
			}
		}
		at := time.Now().Add(-time.Duration(claim.hoursAgo) * time.Hour)
		atClaim := service.NewGroupBuyService(repo, func() time.Time { return at })
		member := auth.NewContext(ctx, auth.Identity{UserID: buyerID, Role: user.RoleUser})
		if _, _, err := atClaim.SaveMyOrder(member, in); err != nil {
			return fmt.Errorf("claims of user%d: %w", claim.buyer+1, err)
		}
		fmt.Fprintf(stdout, "Created claims of user%d in %s\n", claim.buyer+1, bundleGroupBuyTitle)
	}
	return nil
}
