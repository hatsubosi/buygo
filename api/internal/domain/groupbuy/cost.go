package groupbuy

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// CostKind is what a cost paid for; the values are the table's.
type CostKind string

const (
	CostKindOverseasShipping      CostKind = "overseas_shipping"
	CostKindInternationalShipping CostKind = "international_shipping"
	CostKindCustoms               CostKind = "customs"
	CostKindOther                 CostKind = "other"
)

// SplitMethod is how a shared cost is split over the orders (A-9, CO-03);
// the values are the table's.
type SplitMethod string

const (
	SplitByAmount   SplitMethod = "by_amount"
	SplitPerHead    SplitMethod = "per_head"
	SplitByQuantity SplitMethod = "by_quantity"
)

// MaxCostNameRunes is the longest cost name, as the table's CHECK.
const MaxCostNameRunes = 100

// Cost is an expense of a group buy (A-9). Amount is in Currency: TWD or
// the group buy's source currency (CO-06). It touches nobody's payable
// until it is shared and its shares are confirmed (CO-01).
type Cost struct {
	ID               string
	GroupBuyID       string
	Kind             CostKind
	Name             string
	Amount           decimal.Decimal
	Currency         string
	Shared           bool
	SplitMethod      SplitMethod
	ShareConfirmedAt *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
	// The frozen shares, loaded where costs are listed; empty until the
	// sharing is confirmed. Ordered by member name, then order ID.
	ConfirmedShares []*CostShare
}

// CostShare is one order's part of a shared cost: frozen once confirmed,
// or computed now for a preview.
type CostShare struct {
	CostID  string
	OrderID string
	User    *user.User
	Amount  int64
}

// OrderCostShare is a confirmed share as the member's order shows it.
type OrderCostShare struct {
	CostID   string
	CostName string
	Amount   int64
}

// CostInput is a cost as a manager enters it. Amount is a decimal string
// (A-2); an empty SplitMethod means SplitByAmount.
type CostInput struct {
	Kind        CostKind
	Name        string
	Amount      string
	Currency    string
	Shared      bool
	SplitMethod SplitMethod
}

// CheckCost validates in for g (A-2, A-9, CO-06) and returns the cost's
// fields; the caller sets IDs and times. Errors are InvalidArgument.
func (g *GroupBuy) CheckCost(in CostInput) (*Cost, error) {
	switch in.Kind {
	case CostKindOverseasShipping, CostKindInternationalShipping, CostKindCustoms, CostKindOther:
	default:
		return nil, invalid("請選擇費用類別")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, invalid("請填費用名稱")
	}
	if err := CheckRunes("名稱", name, MaxCostNameRunes); err != nil {
		return nil, err
	}
	amount, err := money.ParsePrice("amount", in.Amount)
	if err != nil {
		return nil, err
	}
	if !amount.IsPositive() {
		return nil, invalid("費用金額必須大於 0")
	}
	if in.Currency != "TWD" && in.Currency != g.SourceCurrency {
		return nil, invalid("費用的幣別只能是 TWD 或 %s", g.SourceCurrency)
	}
	method := in.SplitMethod
	switch method {
	case "":
		method = SplitByAmount
	case SplitByAmount, SplitPerHead, SplitByQuantity:
	default:
		return nil, invalid("分攤方式不合法")
	}
	c := &Cost{Kind: in.Kind, Name: name, Amount: amount, Currency: in.Currency, Shared: in.Shared, SplitMethod: method}
	if err := money.CheckAmount("換成台幣後的費用", g.CostTWD(c)); err != nil {
		return nil, err
	}
	return c, nil
}

// CostTWD is c in whole TWD (A-9 twd, CO-06): a TWD amount rounded, any
// other converted with the actual rate, else the quoted one, and rounded.
// Amounts are positive, so rounding half away from zero is half up.
func (g *GroupBuy) CostTWD(c *Cost) int64 {
	amount := c.Amount
	if c.Currency != "TWD" {
		rate := g.ExchangeRate
		if g.ActualExchangeRate != nil {
			rate = *g.ActualExchangeRate
		}
		amount = amount.Mul(rate)
	}
	return amount.Round(0).IntPart()
}

// OrderBasis is one order of a group buy as a cost split sees it: its
// member and its sums, all orders read by one query (A-9).
type OrderBasis struct {
	OrderID string
	User    *user.User
	Totals  OrderTotals
}

// SplitCost splits c over the orders of basis (A-9 shares, CO-03): only
// orders with a non-failed item take part, however they get their goods;
// each takes T × weight / W rounded half up, so the shares may sum to a
// few dollars more or less than T. It returns T and the shares in basis
// order; no shares when nobody takes part (W == 0).
func (g *GroupBuy) SplitCost(c *Cost, basis []OrderBasis) (int64, []*CostShare, error) {
	total := g.CostTWD(c)
	// The rate may have changed since the cost was checked.
	if err := money.CheckAmount("換成台幣後的費用", total); err != nil {
		return 0, nil, err
	}
	pricing := g.Pricing()
	weights := make([]int64, len(basis))
	var sum int64
	for i, b := range basis {
		if b.Totals.Quantity == 0 {
			continue
		}
		switch c.SplitMethod {
		case SplitByAmount:
			weights[i] = pricing.Goods(b.Totals)
		case SplitPerHead:
			weights[i] = 1
		case SplitByQuantity:
			weights[i] = int64(b.Totals.Quantity)
		default:
			return 0, nil, fmt.Errorf("cost %s: split method %q", c.ID, c.SplitMethod)
		}
		sum += weights[i]
	}
	var shares []*CostShare
	if sum == 0 {
		return total, shares, nil
	}
	// share = (2 × T × w + W) / (2 × W), in big integers: T × w can pass
	// int64 for large goods amounts.
	twoT := new(big.Int).Mul(big.NewInt(2), big.NewInt(total))
	w := big.NewInt(sum)
	twoW := new(big.Int).Mul(big.NewInt(2), w)
	for i, b := range basis {
		if b.Totals.Quantity == 0 {
			continue
		}
		n := new(big.Int).Mul(twoT, big.NewInt(weights[i]))
		n.Add(n, w)
		n.Quo(n, twoW)
		shares = append(shares, &CostShare{CostID: c.ID, OrderID: b.OrderID, User: b.User, Amount: n.Int64()})
	}
	return total, shares, nil
}

// SortShares orders shares as members see lists: by member name, then by
// order ID (A-9).
func SortShares(shares []*CostShare) {
	slices.SortFunc(shares, func(a, b *CostShare) int {
		return byMember(a.User, a.OrderID, b.User, b.OrderID)
	})
}

// byMember orders rows by member display name, then by order ID.
func byMember(ua *user.User, a string, ub *user.User, b string) int {
	if c := strings.Compare(ua.DisplayName, ub.DisplayName); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// SharesTotal sums shares.
func SharesTotal(shares []*CostShare) int64 {
	var t int64
	for _, s := range shares {
		t += s.Amount
	}
	return t
}

// CheckCostEditable rejects changing or deleting c once its sharing is
// confirmed (CO-05).
func CheckCostEditable(c *Cost) error {
	if c.ShareConfirmedAt != nil {
		return fmt.Errorf("%w: 這筆費用已確定分攤，請先取消分攤再修改", domainerr.ErrFailedPrecondition)
	}
	return nil
}

// CheckCostConfirmable rejects confirming c when it is not shared or
// already confirmed (A-9).
func CheckCostConfirmable(c *Cost) error {
	if !c.Shared {
		return fmt.Errorf("%w: 這筆費用沒有設定分攤", domainerr.ErrFailedPrecondition)
	}
	if c.ShareConfirmedAt != nil {
		return fmt.Errorf("%w: 這筆費用已經確定分攤了", domainerr.ErrFailedPrecondition)
	}
	return nil
}
