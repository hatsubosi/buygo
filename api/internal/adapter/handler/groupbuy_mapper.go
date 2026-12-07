package handler

import (
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// pageOf reads a request's Page; the service applies defaults and caps.
func pageOf(p *v1.Page) (limit, offset int) {
	if p == nil {
		return 0, 0
	}
	return int(p.Limit), int(p.Offset)
}

// fromProtoSettings passes the settings to the service as sent; the service
// checks them (A-2, PK-08, UR-01).
func fromProtoSettings(s *v1.GroupBuySettings) service.GroupBuySettingsInput {
	if s == nil {
		return service.GroupBuySettingsInput{}
	}
	in := service.GroupBuySettingsInput{
		Title:               s.Title,
		Description:         s.Description,
		CoverImageKey:       s.CoverImageKey,
		Deadline:            toTime(s.Deadline),
		SourceCurrency:      s.SourceCurrency,
		ExchangeRate:        s.ExchangeRate,
		ActualExchangeRate:  s.ActualExchangeRate,
		PricingMode:         groupbuy.PricingMode(s.PricingMode),
		NoticeText:          s.NoticeText,
		ExpectedArrivalText: s.ExpectedArrivalText,
		PickupTiming:        groupbuy.PickupTiming(s.PickupTiming),
		PaymentTiming:       groupbuy.PaymentTiming(s.PaymentTiming),
	}
	if s.Rounding != nil {
		in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethod(s.Rounding.Method), Digit: int(s.Rounding.Digit)}
	}
	if s.Payment != nil {
		in.Payment = &service.PaymentSettingsInput{
			CashEnabled:          s.Payment.CashEnabled,
			TransferEnabled:      s.Payment.TransferEnabled,
			TransferInstructions: s.Payment.TransferInstructions,
		}
	}
	for _, o := range s.PickupOptions {
		in.PickupOptions = append(in.PickupOptions, service.PickupOptionInput{
			Type:        groupbuy.PickupType(o.Type),
			Fee:         o.Fee,
			InfoMode:    groupbuy.PickupInfoMode(o.InfoMode),
			ExternalURL: o.ExternalUrl,
			Note:        o.Note,
		})
	}
	return in
}

// toProtoGroupBuy writes a group buy as the service prepared it for the
// caller; what the caller may not see is already blank.
func toProtoGroupBuy(v *service.GroupBuyView) *v1.GroupBuy {
	if v == nil || v.GroupBuy == nil {
		return nil
	}
	gb := v.GroupBuy
	var deadline, changedAt *timestamppb.Timestamp
	if gb.Deadline != nil {
		deadline = timestamppb.New(*gb.Deadline)
	}
	if gb.PaymentTimingChangedAt != nil {
		changedAt = timestamppb.New(*gb.PaymentTimingChangedAt)
	}
	options := make([]*v1.PickupOption, 0, len(gb.PickupOptions))
	for _, o := range gb.PickupOptions {
		options = append(options, &v1.PickupOption{
			Type:        v1.PickupType(o.Type),
			Fee:         o.Fee,
			InfoMode:    v1.PickupInfoMode(o.InfoMode),
			ExternalUrl: o.ExternalURL,
			Note:        o.Note,
		})
	}
	out := &v1.GroupBuy{
		Id: gb.ID,
		Settings: &v1.GroupBuySettings{
			Title:               gb.Title,
			Description:         gb.Description,
			CoverImageKey:       gb.CoverImageKey,
			Deadline:            deadline,
			SourceCurrency:      gb.SourceCurrency,
			ExchangeRate:        gb.ExchangeRate.String(),
			ActualExchangeRate:  rateString(gb.ActualExchangeRate),
			Rounding:            toProtoRounding(gb.Rounding),
			PricingMode:         v1.PricingMode(gb.PricingMode),
			NoticeText:          gb.NoticeText,
			ExpectedArrivalText: gb.ExpectedArrivalText,
			PickupTiming:        v1.PickupTiming(gb.PickupTiming),
			PaymentTiming:       v1.PaymentTiming(gb.PaymentTiming),
			Payment: &v1.PaymentSettings{
				CashEnabled:          gb.CashEnabled,
				TransferEnabled:      gb.TransferEnabled,
				TransferInstructions: gb.TransferInstructions,
			},
			PickupOptions: options,
		},
		Status:          toProtoLifecycleStatus(gb.Status),
		EffectiveStatus: toProtoLifecycleStatus(v.EffectiveStatus),
		Creator:         toProtoUserRef(gb.Creator),
		// CoverImageUrl stays empty until work item 2-9 serves uploaded images.
		PaymentTimingChangedAt: changedAt,
		CreatedAt:              timestamppb.New(gb.CreatedAt),
		CanManage:              v.CanManage,
		IsCreator:              v.IsCreator,
		ProductCount:           safeIntToInt32(len(gb.Products)),
	}
	if v.CanManage {
		for _, m := range gb.Managers {
			out.Managers = append(out.Managers, toProtoUserRef(m))
		}
		for _, inv := range v.Invites {
			out.Invites = append(out.Invites, toProtoManagerInvite(inv))
		}
		out.OrderCount = safeIntToInt32(v.OrderCount)
	}
	return out
}

func toProtoManagerInvite(inv *groupbuy.ManagerInvite) *v1.ManagerInvite {
	out := &v1.ManagerInvite{
		Id:        inv.ID,
		ExpiresAt: timestamppb.New(inv.ExpiresAt),
		Revoked:   inv.Revoked,
		CreatedAt: timestamppb.New(inv.CreatedAt),
		UsedBy:    toProtoUserRef(inv.UsedBy),
	}
	if inv.UsedAt != nil {
		out.UsedAt = timestamppb.New(*inv.UsedAt)
	}
	return out
}

func toProtoLifecycleStatus(s groupbuy.GroupBuyStatus) v1.LifecycleStatus {
	switch s {
	case groupbuy.GroupBuyStatusDraft:
		return v1.LifecycleStatus_LIFECYCLE_STATUS_DRAFT
	case groupbuy.GroupBuyStatusActive:
		return v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN
	case groupbuy.GroupBuyStatusEnded:
		return v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED
	case groupbuy.GroupBuyStatusArchived:
		return v1.LifecycleStatus_LIFECYCLE_STATUS_ARCHIVED
	default:
		return v1.LifecycleStatus_LIFECYCLE_STATUS_UNSPECIFIED
	}
}

// fromProtoLifecycleStatus reads the status a request asks for; a value the
// enum does not know stays unspecified-like and the service rejects it.
func fromProtoLifecycleStatus(s v1.LifecycleStatus) groupbuy.GroupBuyStatus {
	switch s {
	case v1.LifecycleStatus_LIFECYCLE_STATUS_DRAFT:
		return groupbuy.GroupBuyStatusDraft
	case v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN:
		return groupbuy.GroupBuyStatusActive
	case v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED:
		return groupbuy.GroupBuyStatusEnded
	case v1.LifecycleStatus_LIFECYCLE_STATUS_ARCHIVED:
		return groupbuy.GroupBuyStatusArchived
	default:
		return groupbuy.GroupBuyStatusUnspecified
	}
}

func toProtoRounding(r *groupbuy.RoundingConfig) *v1.Rounding {
	if r == nil {
		return nil
	}
	return &v1.Rounding{Method: toProtoRoundingMethod(r.Method), Digit: safeIntToInt32(r.Digit)}
}

func toProtoProducts(products []*groupbuy.Product) []*v1.Product {
	res := make([]*v1.Product, 0, len(products))
	for _, p := range products {
		res = append(res, toProtoProduct(p))
	}
	return res
}

// toProtoProduct writes a product in the stage 2 shape. Fields the domain
// does not have yet (image keys, source links, per-person limits, ordered
// quantities) are filled by work items 2-6, 2-9 and 3-4.
func toProtoProduct(p *groupbuy.Product) *v1.Product {
	if p == nil {
		return nil
	}
	specs := make([]*v1.ProductSpec, 0, len(p.Specs))
	for _, sp := range p.Specs {
		spec := &v1.ProductSpec{
			Id:        sp.ID,
			Name:      sp.Name,
			IsDefault: sp.IsDefault,
			SortOrder: safeIntToInt32(sp.SortOrder),
		}
		if sp.MaxQuantity != nil {
			maxQty := safeIntToInt32(*sp.MaxQuantity)
			spec.MaxQuantity = &maxQty
		}
		specs = append(specs, spec)
	}
	return &v1.Product{
		Id:            p.ID,
		Name:          p.Name,
		Description:   p.Description,
		ImageUrl:      p.ImageURL,
		PriceOriginal: p.PriceOriginal.String(),
		ExchangeRate:  rateString(p.ExchangeRate),
		Rounding:      toProtoRounding(p.Rounding),
		PriceFinal:    p.PriceFinal,
		SortOrder:     safeIntToInt32(p.SortOrder),
		Specs:         specs,
	}
}

func toProtoCategory(c *groupbuy.Category) *v1.Category {
	if c == nil {
		return nil
	}
	return &v1.Category{
		Id:        c.ID,
		Name:      c.Name,
		SpecNames: c.SpecNames,
	}
}

func toProtoPriceTemplate(pt *groupbuy.PriceTemplate) *v1.PriceTemplate {
	if pt == nil {
		return nil
	}
	var rc *v1.RoundingConfig
	if pt.Rounding != nil {
		rc = &v1.RoundingConfig{
			Method: toProtoRoundingMethod(pt.Rounding.Method),
			Digit:  safeIntToInt32(pt.Rounding.Digit),
		}
	}
	return &v1.PriceTemplate{
		Id:             pt.ID,
		Name:           pt.Name,
		SourceCurrency: pt.SourceCurrency,
		ExchangeRate:   pt.ExchangeRate.String(),
		RoundingConfig: rc,
	}
}

func fromProtoRoundingConfig(rc *v1.RoundingConfig) *groupbuy.RoundingConfig {
	if rc == nil {
		return nil
	}
	return &groupbuy.RoundingConfig{
		Method: groupbuy.RoundingMethod(rc.Method),
		Digit:  int(rc.Digit),
	}
}

// optionalRate parses a rate where empty means "unchanged": it gives zero.
func optionalRate(s string) (decimal.Decimal, error) {
	rate, err := money.ParseOptionalRate("exchange_rate", s)
	if err != nil || rate == nil {
		return decimal.Decimal{}, err
	}
	return *rate, nil
}

// rateString writes an optional rate; nil (inherited) is the empty string.
func rateString(r *decimal.Decimal) string {
	if r == nil {
		return ""
	}
	return r.String()
}
