package handler

import (
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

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
		Visibility:          fromProtoVisibility(s.Visibility),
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
	in.OrganizerContacts, in.OrganizerVisibility = fromProtoOrganizerContacts(s.OrganizerContacts)
	if s.Proxy != nil {
		in.Proxy = &service.ProxySettingsInput{
			ProposalsOpen: s.Proxy.ProposalsOpen, PendingLimit: int(s.Proxy.PendingLimit),
			FeeKind: toProxyFeeKind(s.Proxy.FeeKind), FeeAmount: s.Proxy.FeeAmount, FeePercent: s.Proxy.FeePercent,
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
func toProtoGroupBuy(v *service.GroupBuyView, img image.PublicBase) *v1.GroupBuy {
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
			Type:        v1.PickupType(safeIntToInt32(o.Type)),
			Fee:         o.Fee,
			InfoMode:    v1.PickupInfoMode(safeIntToInt32(o.InfoMode)),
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
			ActualExchangeRate:  decimalString(gb.ActualExchangeRate),
			Rounding:            toProtoRounding(gb.Rounding),
			PricingMode:         v1.PricingMode(safeIntToInt32(gb.PricingMode)),
			NoticeText:          gb.NoticeText,
			ExpectedArrivalText: gb.ExpectedArrivalText,
			PickupTiming:        v1.PickupTiming(safeIntToInt32(gb.PickupTiming)),
			PaymentTiming:       v1.PaymentTiming(safeIntToInt32(gb.PaymentTiming)),
			Payment: &v1.PaymentSettings{
				CashEnabled:          gb.CashEnabled,
				TransferEnabled:      gb.TransferEnabled,
				TransferInstructions: gb.TransferInstructions,
			},
			PickupOptions:     options,
			OrganizerContacts: toProtoOrganizerContacts(gb.OrganizerContacts),
			Visibility:        toProtoVisibility(gb.Visibility),
			Proxy:             toProtoProxySettings(gb),
		},
		Status:                 toProtoLifecycleStatus(gb.Status),
		EffectiveStatus:        toProtoLifecycleStatus(v.EffectiveStatus),
		Creator:                toProtoUserRef(gb.Creator),
		CoverImageUrl:          img.URL(gb.CoverImageKey, ""),
		PaymentTimingChangedAt: changedAt,
		CreatedAt:              timestamppb.New(gb.CreatedAt),
		CanManage:              v.CanManage,
		IsCreator:              v.IsCreator,
		ProductCount:           safeIntToInt32(len(gb.ListedProducts())),
		VipExchangeRate:        decimalString(gb.VIPExchangeRate),
		ViewerIsVip:            v.ViewerIsVIP,
	}
	if v.CanManage {
		for _, m := range gb.Managers {
			out.Managers = append(out.Managers, toProtoUserRef(m))
		}
		for _, inv := range v.Invites {
			out.Invites = append(out.Invites, toProtoManagerInvite(inv))
		}
		out.OrderCount = safeIntToInt32(v.OrderCount)
		out.MailEnabled = v.MailEnabled
		out.DiscordEnabled = v.DiscordEnabled
		out.DiscordWebhookSet, out.DiscordWebhookFailed = v.GroupBuy.DiscordSet, v.GroupBuy.DiscordFailed
		if gb.UnpaidRemindedAt != nil {
			out.UnpaidRemindedAt = timestamppb.New(*gb.UnpaidRemindedAt)
		}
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

func toProtoProducts(products []*groupbuy.Product, img image.PublicBase) []*v1.Product {
	res := make([]*v1.Product, 0, len(products))
	for _, p := range products {
		res = append(res, toProtoProduct(p, img))
	}
	return res
}

// toProtoProduct writes a product with its specs' ordered and remaining
// quantities; image addresses come from img.
func toProtoProduct(p *groupbuy.Product, img image.PublicBase) *v1.Product {
	if p == nil {
		return nil
	}
	specs := make([]*v1.ProductSpec, 0, len(p.Specs))
	for _, sp := range p.Specs {
		specs = append(specs, &v1.ProductSpec{
			Id:              sp.ID,
			Name:            sp.Name,
			IsDefault:       sp.IsDefault,
			MaxQuantity:     optionalInt32(sp.MaxQuantity),
			PerPersonLimit:  optionalInt32(sp.PerPersonLimit),
			ImageKey:        sp.ImageKey,
			ImageUrl:        img.URL(sp.ImageKey, sp.ExternalImageURL),
			SourceUrl:       sp.SourceURL,
			SortOrder:       safeIntToInt32(sp.SortOrder),
			OrderedQuantity: safeIntToInt32(sp.OrderedQuantity),
			Remaining:       optionalInt32(sp.Remaining()),
			PriceOriginal:   decimalString(sp.PriceOriginal),
			PriceFinal:      sp.PriceFinal,
			VipPriceFinal:   sp.VIPPriceFinal,

			ProxyFeeFinal:    sp.ProxyFeeFinal,
			VipProxyFeeFinal: sp.VIPProxyFeeFinal,
			BundleQuantity:   optionalInt32(sp.BundleQuantity),
		})
	}
	return &v1.Product{
		Bundle:         toProtoBundle(p),
		Id:             p.ID,
		Name:           p.Name,
		Description:    p.Description,
		ImageKey:       p.ImageKey,
		ImageUrl:       img.URL(p.ImageKey, p.ExternalImageURL),
		PriceOriginal:  p.PriceOriginal.String(),
		ExchangeRate:   decimalString(p.ExchangeRate),
		Rounding:       toProtoRounding(p.Rounding),
		PriceFinal:     p.PriceFinal,
		VipPriceFinal:  p.VIPPriceFinal,
		SourceUrl:      p.SourceURL,
		SortOrder:      safeIntToInt32(p.SortOrder),
		Specs:          specs,
		Proposer:       toProtoUserRef(p.Proposer),
		MemberProposed: p.ProposedBy != "",
	}
}

// toProtoBundle is the bundle settings and price of a bundle product; nil
// for an ordinary one.
func toProtoBundle(p *groupbuy.Product) *v1.ProductBundle {
	if !p.IsBundle() {
		return nil
	}
	opening := v1.BundleOpening_BUNDLE_OPENING_MANAGERS
	if p.BundleOpening == groupbuy.BundleOpeningMembers {
		opening = v1.BundleOpening_BUNDLE_OPENING_MEMBERS
	}
	total, vip := p.BundlePrice()
	return &v1.ProductBundle{Opening: opening, MaxBundles: safeIntToInt32(p.BundleMax), PriceTotal: total, VipPriceTotal: vip,
		Bundles: toProtoBundleCounts(p)}
}

// toProtoBundleCounts is what everyone sees of the opened bundles: numbers
// and counts, nobody (BD-44).
func toProtoBundleCounts(p *groupbuy.Product) []*v1.BundleCount {
	var out []*v1.BundleCount
	for _, b := range p.Bundles {
		c := &v1.BundleCount{Id: b.ID, Number: safeIntToInt32(b.Number), Settled: b.SettledAt != nil, Failed: b.FailedAt != nil}
		for _, s := range p.Specs {
			if s.BundleQuantity != nil {
				c.Pieces = append(c.Pieces, &v1.PieceCount{SpecId: s.ID, Claimed: safeIntToInt32(b.Claimed[s.ID])})
			}
		}
		out = append(out, c)
	}
	return out
}

// fromProtoBundleInput keeps an opening that is neither as empty, which the
// service refuses.
func fromProtoBundleInput(b *v1.BundleInput) *service.BundleInput {
	if b == nil {
		return nil
	}
	in := &service.BundleInput{MaxBundles: int(b.MaxBundles)}
	switch b.Opening {
	case v1.BundleOpening_BUNDLE_OPENING_MANAGERS:
		in.Opening = groupbuy.BundleOpeningManagers
	case v1.BundleOpening_BUNDLE_OPENING_MEMBERS:
		in.Opening = groupbuy.BundleOpeningMembers
	}
	return in
}

func optionalInt32(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := safeIntToInt32(*n)
	return &v
}

func fromOptionalInt32(n *int32) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}

// fromProtoProductInput passes a product to the service as sent; the service
// checks it (A-1e, A-2, UR-01). A spec ID that is not a uuid is NotFound,
// like any ID that names nothing.
func fromProtoProductInput(p *v1.ProductInput) (service.ProductInput, error) {
	for _, sp := range p.GetSpecs() {
		if sp.Id != "" {
			if err := checkID(sp.Id); err != nil {
				return service.ProductInput{}, err
			}
		}
	}
	return fromProtoProductItem(p), nil
}

// fromProtoProductItem converts without looking at spec IDs: a batch reports
// a spec ID as an error of that item, not of the request.
func fromProtoProductItem(p *v1.ProductInput) service.ProductInput {
	if p == nil {
		return service.ProductInput{}
	}
	in := service.ProductInput{
		Name:             p.Name,
		Description:      p.Description,
		ImageKey:         p.ImageKey,
		ExternalImageURL: p.ExternalImageUrl,
		PriceOriginal:    p.PriceOriginal,
		ExchangeRate:     p.ExchangeRate,
		SourceURL:        p.SourceUrl,
		Bundle:           fromProtoBundleInput(p.Bundle),
	}
	if p.Rounding != nil {
		in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethod(p.Rounding.Method), Digit: int(p.Rounding.Digit)}
	}
	for _, sp := range p.Specs {
		in.Specs = append(in.Specs, service.SpecInput{
			ID:               sp.Id,
			Name:             sp.Name,
			MaxQuantity:      fromOptionalInt32(sp.MaxQuantity),
			PerPersonLimit:   fromOptionalInt32(sp.PerPersonLimit),
			ImageKey:         sp.ImageKey,
			ExternalImageURL: sp.ExternalImageUrl,
			SourceURL:        sp.SourceUrl,
			PriceOriginal:    sp.PriceOriginal,
			BundleQuantity:   fromOptionalInt32(sp.BundleQuantity),
		})
	}
	return in
}

func toProtoRateRoundingTemplate(t *groupbuy.RateRoundingTemplate) *v1.RateRoundingTemplate {
	return &v1.RateRoundingTemplate{
		Id:             t.ID,
		Name:           t.Name,
		SourceCurrency: t.SourceCurrency,
		ExchangeRate:   t.ExchangeRate.String(),
		Rounding:       toProtoRounding(&t.Rounding),
	}
}

// fromProtoRateRoundingTemplate passes the template to the service as sent;
// the service checks it (A-2).
func fromProtoRateRoundingTemplate(t *v1.RateRoundingTemplate) service.RateRoundingTemplateInput {
	if t == nil {
		return service.RateRoundingTemplateInput{}
	}
	in := service.RateRoundingTemplateInput{Name: t.Name, SourceCurrency: t.SourceCurrency, ExchangeRate: t.ExchangeRate}
	if t.Rounding != nil {
		in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethod(t.Rounding.Method), Digit: int(t.Rounding.Digit)}
	}
	return in
}

func toProtoSpecTemplate(t *groupbuy.SpecTemplate) *v1.SpecTemplate {
	return &v1.SpecTemplate{Id: t.ID, Name: t.Name, SpecNames: t.SpecNames}
}

func fromProtoSpecTemplate(t *v1.SpecTemplate) service.SpecTemplateInput {
	if t == nil {
		return service.SpecTemplateInput{}
	}
	return service.SpecTemplateInput{Name: t.Name, SpecNames: t.SpecNames}
}

// decimalString writes an optional rate or price; nil (inherited, none) is
// the empty string.
func decimalString(r *decimal.Decimal) string {
	if r == nil {
		return ""
	}
	return r.String()
}

// toProxyFeeKind maps a fee kind as sent; unspecified is none, a value that
// does not exist stays one for the service to refuse.
func toProxyFeeKind(k v1.ProxyFeeKind) groupbuy.ProxyFeeKind {
	switch k {
	case v1.ProxyFeeKind_PROXY_FEE_KIND_UNSPECIFIED, v1.ProxyFeeKind_PROXY_FEE_KIND_NONE:
		return groupbuy.ProxyFeeKindNone
	case v1.ProxyFeeKind_PROXY_FEE_KIND_FIXED:
		return groupbuy.ProxyFeeKindFixed
	case v1.ProxyFeeKind_PROXY_FEE_KIND_PERCENT:
		return groupbuy.ProxyFeeKindPercent
	default:
		return -1
	}
}

func toProtoProxySettings(gb *groupbuy.GroupBuy) *v1.ProxySettings {
	out := &v1.ProxySettings{
		ProposalsOpen: gb.ProposalsOpen,
		PendingLimit:  safeIntToInt32(gb.ProposalPendingLimit),
		FeeKind:       v1.ProxyFeeKind_PROXY_FEE_KIND_NONE,
	}
	switch gb.ProxyFee.Kind {
	case groupbuy.ProxyFeeKindFixed:
		out.FeeKind, out.FeeAmount = v1.ProxyFeeKind_PROXY_FEE_KIND_FIXED, gb.ProxyFee.Amount
	case groupbuy.ProxyFeeKindPercent:
		out.FeeKind, out.FeePercent = v1.ProxyFeeKind_PROXY_FEE_KIND_PERCENT, gb.ProxyFee.Percent.String()
	}
	return out
}
