package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
)

func (h *GroupBuyHandler) SaveMyOrder(ctx context.Context, req *connect.Request[v1.SaveMyOrderRequest]) (*connect.Response[v1.SaveMyOrderResponse], error) {
	m := req.Msg
	if err := checkID(m.GroupBuyId); err != nil {
		return nil, err
	}
	in := service.SaveMyOrderInput{GroupBuyID: m.GroupBuyId, NoticeAgreed: m.NoticeAgreed}
	var err error
	if in.Items, err = fromProtoWants(m.Items); err != nil {
		return nil, err
	}
	for _, nb := range m.OpenBundles {
		if err := checkIDs([]string{nb.Id, nb.ProductId}); err != nil {
			return nil, err
		}
		pieces, err := fromProtoWants(nb.Pieces)
		if err != nil {
			return nil, err
		}
		in.OpenBundles = append(in.OpenBundles, service.NewBundle{ID: nb.Id, ProductID: nb.ProductId, Pieces: pieces})
	}
	if c := m.Contact; c != nil {
		platform, _ := fromProtoContactPlatform(c.Platform)
		in.Contact = service.ContactInput{Platform: platform, Handle: c.Handle, Note: c.Note}
	}
	if p := m.Pickup; p != nil {
		in.Pickup = &service.PickupInput{
			Type: groupbuy.PickupType(p.Type), RecipientName: p.RecipientName, RecipientPhone: p.RecipientPhone,
			Address: p.Address, StoreBrand: p.StoreBrand, StoreName: p.StoreName,
		}
	}
	v, cancelled, err := h.svc.SaveMyOrder(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SaveMyOrderResponse{Order: toProtoOrder(h.images, v, forOrderOwner), Cancelled: cancelled}), nil
}

func (h *GroupBuyHandler) GetMyGroupBuyOrder(ctx context.Context, req *connect.Request[v1.GetMyGroupBuyOrderRequest]) (*connect.Response[v1.GetMyGroupBuyOrderResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	v, err := h.svc.GetMyGroupBuyOrder(ctx, req.Msg.GroupBuyId)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetMyGroupBuyOrderResponse{Order: toProtoOrder(h.images, v, forOrderOwner)}), nil
}

func (h *GroupBuyHandler) GetMyOrders(ctx context.Context, req *connect.Request[v1.GetMyOrdersRequest]) (*connect.Response[v1.GetMyOrdersResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.GetMyOrders(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.Order, 0, len(views))
	for _, v := range views {
		out = append(out, toProtoOrder(h.images, v, forOrderOwner))
	}
	return connect.NewResponse(&v1.GetMyOrdersResponse{Orders: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) UpdateMyPickup(ctx context.Context, req *connect.Request[v1.UpdateMyPickupRequest]) (*connect.Response[v1.UpdateMyPickupResponse], error) {
	m := req.Msg
	if err := checkID(m.OrderId); err != nil {
		return nil, err
	}
	in := service.UpdateMyPickupInput{OrderID: m.OrderId, ExternalDone: m.ExternalDone}
	if p := m.Pickup; p != nil {
		in.Pickup = &service.PickupInput{
			Type: groupbuy.PickupType(p.Type), RecipientName: p.RecipientName, RecipientPhone: p.RecipientPhone,
			Address: p.Address, StoreBrand: p.StoreBrand, StoreName: p.StoreName,
		}
	}
	v, err := h.svc.UpdateMyPickup(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateMyPickupResponse{Order: toProtoOrder(h.images, v, forOrderOwner)}), nil
}

// orderAudience says whose eyes an order is for (QR-03): its owner, by the
// RPCs only they can call, gets the pickup code.
type orderAudience int

const (
	forOrderOwner orderAudience = iota
	forOrderManager
)

// fromProtoWants maps the wanted quantities of a save or an adjustment.
func fromProtoWants(items []*v1.DesiredQuantity) ([]service.DesiredQuantity, error) {
	var out []service.DesiredQuantity
	for _, it := range items {
		if err := checkID(it.SpecId); err != nil {
			return nil, err
		}
		if it.BundleId != "" {
			if err := checkID(it.BundleId); err != nil {
				return nil, err
			}
		}
		out = append(out, service.DesiredQuantity{SpecID: strings.ToLower(it.SpecId), Quantity: int(it.Quantity), BundleID: it.BundleId})
	}
	return out, nil
}

// toProtoOrder maps an order view; nil stays nil.
func toProtoOrder(img image.PublicBase, v *service.OrderView, to orderAudience) *v1.Order {
	if v == nil {
		return nil
	}
	o := v.Order
	platform, _ := toProtoContactPlatform(o.ContactPlatform)
	out := &v1.Order{
		Id:                   o.ID,
		GroupBuyId:           o.GroupBuyID,
		GroupBuyTitle:        v.GroupBuy.Title,
		User:                 toProtoUserRef(o.User),
		Contact:              &v1.Contact{Platform: platform, Handle: o.ContactHandle, Note: o.Note},
		ShippingFee:          o.ShippingFee,
		PickupExternalUrl:    v.PickupExternalURL,
		GoodsAmount:          v.Amounts.Goods,
		ProxyFee:             v.Amounts.ProxyFee,
		Summary:              toProtoPaymentSummary(v.Amounts.Summary),
		CreatedAt:            timestamppb.New(o.CreatedAt),
		CanEditItems:         v.CanEditItems,
		CanCancel:            v.CanCancel,
		NeedsPickupChoice:    v.NeedsPickupChoice,
		PaymentTiming:        v1.PaymentTiming(safeIntToInt32(v.GroupBuy.PaymentTiming)),
		PaymentTimingChanged: v.PaymentTimingChanged,
		PickupNote:           v.PickupNote,
		GroupBuyStatus:       toProtoLifecycleStatus(v.GroupBuyStatus),

		GroupBuyCoverImageUrl: img.URL(v.GroupBuy.CoverImageKey, ""),
	}
	if to == forOrderOwner {
		out.PickupCode = o.PickupCode
	}
	if d := v.GroupBuy.Deadline; d != nil {
		out.GroupBuyDeadline = timestamppb.New(*d)
	}
	if o.PickupType != groupbuy.PickupTypeUnspecified {
		out.Pickup = &v1.Pickup{
			Type: v1.PickupType(safeIntToInt32(o.PickupType)), RecipientName: o.RecipientName, RecipientPhone: o.RecipientPhone,
			Address: o.Address, StoreBrand: o.StoreBrand, StoreName: o.StoreName,
		}
	}
	if o.PickupExternalDoneAt != nil {
		out.PickupExternalDoneAt = timestamppb.New(*o.PickupExternalDoneAt)
	}
	if o.NoticeAgreedAt != nil {
		out.NoticeAgreedAt = timestamppb.New(*o.NoticeAgreedAt)
	}
	for _, it := range o.Items {
		product, spec := v.ItemNames(it)
		item := &v1.OrderItem{
			Id: it.ID, ProductId: it.ProductID, SpecId: it.SpecID, ProductName: product, SpecName: spec,
			Quantity: safeIntToInt32(it.Quantity), UnitPrice: it.UnitPrice,
			Status: toProtoOrderItemStatus(it.Status), OrderedAt: timestamppb.New(it.OrderedAt),
			MemberProposed: v.MemberProposed(it),
			BundleId:       it.BundleID, BundleNumber: safeIntToInt32(it.BundleNumber), BundleFallback: it.BundleFallback,
		}
		// A line has a pinned fee where it has a pinned price (PX-25).
		if it.UnitPrice != nil {
			item.UnitProxyFee = &it.UnitFee
		}
		out.Items = append(out.Items, item)
	}
	for _, a := range o.Adjustments {
		out.Adjustments = append(out.Adjustments, &v1.OrderAdjustment{
			Id: a.ID, Label: a.Label, Amount: a.Amount, CreatedAt: timestamppb.New(a.CreatedAt),
		})
	}
	for _, b := range v.Bundles {
		out.Bundles = append(out.Bundles, &v1.OwnedBundle{
			BundleId: b.ID, ProductId: b.ProductID, ProductName: b.ProductName, Number: safeIntToInt32(b.Number),
			SelfOpened: b.SelfOpened, Settled: b.Settled, Ordered: b.Ordered, Unclaimed: safeIntToInt32(b.Unclaimed),
			FallAmount: b.FallAmount, CanCancel: b.CanCancel, OthersClaimed: b.OthersClaimed,
			ClaimedAmount: b.ClaimedAmount, OwnerTotal: b.OwnerTotal,
		})
	}
	out.BundlesFallTotal = v.BundlesFallTotal
	out.TrackingNumbers = toProtoTrackingNumbers(o.TrackingNumbers)
	for _, s := range o.CostShares {
		out.CostShares = append(out.CostShares, &v1.OrderCostShare{CostId: s.CostID, CostName: s.CostName, Amount: s.Amount})
	}
	for _, p := range o.Payments {
		out.Payments = append(out.Payments, toProtoPayment(p, o.UserID))
	}
	return out
}

func toProtoPaymentSummary(s payment.Summary) *v1.PaymentSummary {
	return &v1.PaymentSummary{
		Payable: s.Payable, ConfirmedAmount: s.Confirmed, PendingAmount: s.Pending,
		Difference: s.Difference, Status: v1.PaymentStatus(safeIntToInt32(s.Status)),
	}
}

// toProtoPayment maps a payment record of an order or registration owned
// by ownerID.
func toProtoPayment(p *payment.Record, ownerID string) *v1.Payment {
	out := &v1.Payment{
		Id:                p.ID,
		Method:            toProtoPaymentMethod(p.Method),
		AccountLast5:      p.AccountLast5,
		Amount:            p.Amount,
		PaidAt:            timestamppb.New(p.PaidAt),
		Status:            toProtoPaymentRecordStatus(p.Status),
		RejectReason:      p.RejectReason,
		RecordedByManager: p.RecordedBy != ownerID,
		CreatedAt:         timestamppb.New(p.CreatedAt),
	}
	if p.ConfirmedAt != nil {
		out.ConfirmedAt = timestamppb.New(*p.ConfirmedAt)
	}
	return out
}

func toProtoPaymentMethod(m payment.Method) v1.PaymentMethod {
	switch m {
	case payment.MethodCash:
		return v1.PaymentMethod_PAYMENT_METHOD_CASH
	case payment.MethodTransfer:
		return v1.PaymentMethod_PAYMENT_METHOD_TRANSFER
	}
	return v1.PaymentMethod_PAYMENT_METHOD_UNSPECIFIED
}

func toProtoPaymentRecordStatus(s payment.RecordStatus) v1.PaymentRecordStatus {
	switch s {
	case payment.RecordPending:
		return v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_PENDING
	case payment.RecordConfirmed:
		return v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_CONFIRMED
	case payment.RecordRejected:
		return v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_REJECTED
	}
	return v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_UNSPECIFIED
}

// orderItemStatuses pairs the stored item status with the API enum.
var orderItemStatuses = map[groupbuy.OrderItemStatus]v1.OrderItemStatus{
	groupbuy.OrderItemStatusUnordered:       v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED,
	groupbuy.OrderItemStatusOrdered:         v1.OrderItemStatus_ORDER_ITEM_STATUS_ORDERED,
	groupbuy.OrderItemStatusArrivedOverseas: v1.OrderItemStatus_ORDER_ITEM_STATUS_ARRIVED_OVERSEAS,
	groupbuy.OrderItemStatusShippedOverseas: v1.OrderItemStatus_ORDER_ITEM_STATUS_SHIPPED_OVERSEAS,
	groupbuy.OrderItemStatusArrivedDomestic: v1.OrderItemStatus_ORDER_ITEM_STATUS_ARRIVED_DOMESTIC,
	groupbuy.OrderItemStatusDelivered:       v1.OrderItemStatus_ORDER_ITEM_STATUS_DELIVERED,
	groupbuy.OrderItemStatusFailed:          v1.OrderItemStatus_ORDER_ITEM_STATUS_FAILED,
}

func toProtoOrderItemStatus(s groupbuy.OrderItemStatus) v1.OrderItemStatus {
	return orderItemStatuses[s]
}

func (h *GroupBuyHandler) CancelOrder(ctx context.Context, req *connect.Request[v1.CancelOrderRequest]) (*connect.Response[v1.CancelOrderResponse], error) {
	if err := checkID(req.Msg.OrderId); err != nil {
		return nil, err
	}
	if err := h.svc.CancelOrder(ctx, req.Msg.OrderId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CancelOrderResponse{}), nil
}

func (h *GroupBuyHandler) AddMyPayment(ctx context.Context, req *connect.Request[v1.AddMyPaymentRequest]) (*connect.Response[v1.AddMyPaymentResponse], error) {
	if err := checkID(req.Msg.OrderId); err != nil {
		return nil, err
	}
	v, err := h.svc.AddMyPayment(ctx, req.Msg.OrderId, fromProtoPaymentInput(req.Msg.Payment))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddMyPaymentResponse{Order: toProtoOrder(h.images, v, forOrderOwner)}), nil
}

func (h *GroupBuyHandler) UpdateMyPayment(ctx context.Context, req *connect.Request[v1.UpdateMyPaymentRequest]) (*connect.Response[v1.UpdateMyPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateMyPayment(ctx, req.Msg.PaymentId, fromProtoPaymentInput(req.Msg.Payment))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateMyPaymentResponse{Order: toProtoOrder(h.images, v, forOrderOwner)}), nil
}

func (h *GroupBuyHandler) DeleteMyPayment(ctx context.Context, req *connect.Request[v1.DeleteMyPaymentRequest]) (*connect.Response[v1.DeleteMyPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.DeleteMyPayment(ctx, req.Msg.PaymentId)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteMyPaymentResponse{Order: toProtoOrder(h.images, v, forOrderOwner)}), nil
}

// fromProtoPaymentInput maps a PaymentInput; a missing message or paid_at
// is left for the service to reject.
func fromProtoPaymentInput(p *v1.PaymentInput) service.PaymentInput {
	if p == nil {
		return service.PaymentInput{}
	}
	in := service.PaymentInput{AccountLast5: p.AccountLast5, Amount: p.Amount}
	switch p.Method {
	case v1.PaymentMethod_PAYMENT_METHOD_CASH:
		in.Method = payment.MethodCash
	case v1.PaymentMethod_PAYMENT_METHOD_TRANSFER:
		in.Method = payment.MethodTransfer
	}
	if p.PaidAt != nil {
		t := p.PaidAt.AsTime()
		in.PaidAt = &t
	}
	return in
}
