package service

import (
	"context"
	"strconv"
	"strings"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// vipWriteCheck is who may change a group buy's VIP rate and list, and when
// (VP-07): the creator and sysadmins (GB-12), never while archived.
func vipWriteCheck(c caller, gb *groupbuy.GroupBuy) error {
	if err := creatorOnlyCheck(c, gb); err != nil {
		return err
	}
	if gb.Status == groupbuy.GroupBuyStatusArchived {
		return failed("團購已封存，請先還原成已截止")
	}
	return nil
}

// SetGroupBuyVipRate sets, or with an empty string clears, the VIP rate
// (VP-02) and reprices every product; lines already saved keep their price.
// It returns the group buy and the products whose prices changed. Any product
// whose converted price would pass money.MaxAmount rejects the change.
func (s *GroupBuyService) SetGroupBuyVipRate(ctx context.Context, groupBuyID, rate string) (*GroupBuyView, []*groupbuy.Product, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, nil, err
	}
	vipRate, err := money.ParseOptionalRate("vip_exchange_rate", rate)
	if err != nil {
		return nil, nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	var repriced []*groupbuy.Product
	updated, err := s.repo.SetVipRate(ctx, groupBuyID, func(gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
		if err := vipWriteCheck(c, gb); err != nil {
			return nil, err
		}
		before := make(map[string]string, len(gb.Products))
		for _, p := range gb.Products {
			before[p.ID] = priceKey(p)
		}
		gb.VIPExchangeRate = vipRate
		gb.UpdatedAt = s.now()
		gb.RecomputePrices()
		for _, p := range gb.Products {
			if errs := priceLimitErrors(p); len(errs) > 0 {
				return nil, invalid("商品「%s」%s", p.Name, errs[0].Message)
			}
			if priceKey(p) != before[p.ID] {
				repriced = append(repriced, p)
			}
		}
		return gb, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return s.view(updated, c, groupbuy.AccessManage), repriced, nil
}

// priceKey is prices as one comparable value.
func priceKey(p *groupbuy.Product) string {
	var b strings.Builder
	for _, v := range prices(p) {
		b.WriteString(strconv.FormatInt(v, 10))
		b.WriteByte(' ')
	}
	return b.String()
}

// ListGroupBuyVips lists the group buy's VIPs for its managers (VP-07).
func (s *GroupBuyService) ListGroupBuyVips(ctx context.Context, groupBuyID string, limit, offset int) ([]*user.User, int, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, 0, err
	}
	c := caller{id: userID, role: role, ok: true}
	limit, offset = pageBounds(limit, offset)
	return s.repo.ListVips(ctx, groupBuyID, limit, offset, func(gb *groupbuy.GroupBuy) error {
		return manageCheck(c, gb)
	})
}

// AddGroupBuyVip makes a user a VIP of the group buy (VP-07). The creator,
// managers and suspended users may be one; a deleted user is NotFound.
func (s *GroupBuyService) AddGroupBuyVip(ctx context.Context, groupBuyID, targetID string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.AddVips(ctx, groupBuyID, "", []string{targetID}, s.now(), func(gb *groupbuy.GroupBuy) error {
		return vipWriteCheck(c, gb)
	})
}

// RemoveGroupBuyVip takes a user off the VIP list; NotFound when they are not
// on it (VP-07). Their lines keep their unit prices.
func (s *GroupBuyService) RemoveGroupBuyVip(ctx context.Context, groupBuyID, targetID string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.RemoveVip(ctx, groupBuyID, targetID, func(gb *groupbuy.GroupBuy) error {
		return vipWriteCheck(c, gb)
	})
}

// AddGroupBuyVipsFromFavorites makes people from the caller's own
// favourite-VIP list VIPs (VP-10); a sysadmin uses their own list. Access
// tokens may, like any other setting of the group buy.
func (s *GroupBuyService) AddGroupBuyVipsFromFavorites(ctx context.Context, groupBuyID string, userIDs []string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.AddVips(ctx, groupBuyID, userID, uniqueIDs(userIDs), s.now(), func(gb *groupbuy.GroupBuy) error {
		if err := vipWriteCheck(c, gb); err != nil {
			return err
		}
		if len(userIDs) < 1 || len(userIDs) > user.MaxFavoriteVips {
			return invalid("一次要加 1 到 %d 位 VIP", user.MaxFavoriteVips)
		}
		return nil
	})
}
