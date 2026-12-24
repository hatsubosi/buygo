package handler

import (
	"context"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// ListPastBundles lists the caller's earlier bundle products (BD-08).
func (h *GroupBuyHandler) ListPastBundles(ctx context.Context, req *connect.Request[v1.ListPastBundlesRequest]) (*connect.Response[v1.ListPastBundlesResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	if req.Msg.ExcludeGroupBuyId != "" {
		if err := checkID(req.Msg.ExcludeGroupBuyId); err != nil {
			return nil, err
		}
	}
	bundles, total, err := h.svc.ListPastBundles(ctx, req.Msg.Name, req.Msg.ExcludeGroupBuyId, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.PastBundle, 0, len(bundles))
	for _, b := range bundles {
		pieces := make([]*v1.PastPiece, 0, len(b.Pieces))
		for _, p := range b.Pieces {
			pieces = append(pieces, &v1.PastPiece{Name: p.Name, BundleQuantity: safeIntToInt32(p.BundleQuantity), PriceOriginal: p.PriceOriginal.String()})
		}
		out = append(out, &v1.PastBundle{ProductId: b.ProductID, GroupBuyTitle: b.GroupBuyTitle, Name: b.Name,
			SourceCurrency: b.SourceCurrency, PriceOriginal: b.PriceOriginal.String(), Pieces: pieces,
			CreatedAt: timestamppb.New(b.CreatedAt)})
	}
	return connect.NewResponse(&v1.ListPastBundlesResponse{Bundles: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

// ListBundles lists the opened bundles of a group buy (BD-43).
func (h *GroupBuyHandler) ListBundles(ctx context.Context, req *connect.Request[v1.ListBundlesRequest]) (*connect.Response[v1.ListBundlesResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	if req.Msg.ProductId != "" {
		if err := checkID(req.Msg.ProductId); err != nil {
			return nil, err
		}
	}
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.ListBundles(ctx, service.ListBundlesInput{
		GroupBuyID: req.Msg.GroupBuyId, ProductID: strings.ToLower(req.Msg.ProductId), Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.Bundle, 0, len(views))
	for _, v := range views {
		out = append(out, toProtoOpenBundle(v))
	}
	return connect.NewResponse(&v1.ListBundlesResponse{Bundles: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

// CancelMyBundle gives up the caller's bundle (BD-21).
func (h *GroupBuyHandler) CancelMyBundle(ctx context.Context, req *connect.Request[v1.CancelMyBundleRequest]) (*connect.Response[v1.CancelMyBundleResponse], error) {
	if err := checkID(req.Msg.BundleId); err != nil {
		return nil, err
	}
	view, cancelled, err := h.svc.CancelMyBundle(ctx, req.Msg.BundleId)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.CancelMyBundleResponse{OrderCancelled: cancelled}
	if view != nil {
		out.Order = toProtoOrder(h.images, view, forOrderOwner)
	}
	return connect.NewResponse(out), nil
}

// OpenBundle opens a bundle for the person who will own it (BD-12).
func (h *GroupBuyHandler) OpenBundle(ctx context.Context, req *connect.Request[v1.OpenBundleRequest]) (*connect.Response[v1.OpenBundleResponse], error) {
	if err := checkIDs([]string{req.Msg.Id, req.Msg.ProductId, req.Msg.UserId}); err != nil {
		return nil, err
	}
	in := service.OpenBundleInput{ID: strings.ToLower(req.Msg.Id), ProductID: strings.ToLower(req.Msg.ProductId),
		UserID: strings.ToLower(req.Msg.UserId)}
	if c := req.Msg.Contact; c != nil {
		platform, _ := fromProtoContactPlatform(c.Platform)
		in.Contact = &service.ContactInput{Platform: platform, Handle: c.Handle, Note: c.Note}
	}
	view, err := h.svc.OpenBundle(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.OpenBundleResponse{Bundle: toProtoOpenBundle(view)}), nil
}

func toProtoBundlePerson(p service.BundlePerson) *v1.BundlePerson {
	return &v1.BundlePerson{DisplayName: p.DisplayName, Me: p.Me, UserId: p.UserID, OrderId: p.OrderID}
}

// optionalTimestamp is nil for a moment that has not come.
func optionalTimestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

// toProtoOpenBundle maps a view as it is: what the reader may not see is already
// empty in it.
func toProtoOpenBundle(v *service.BundleView) *v1.Bundle {
	b := v.Bundle
	out := &v1.Bundle{
		Id: b.ID, ProductId: b.ProductID, Number: safeIntToInt32(b.Number), SelfOpened: b.SelfOpened,
		Owner: toProtoBundlePerson(v.Owner), Unclaimed: safeIntToInt32(v.Unclaimed),
		SettledAt: optionalTimestamp(b.SettledAt), OrderedAt: optionalTimestamp(b.OrderedAt), FailedAt: optionalTimestamp(b.FailedAt),
	}
	if v.Money {
		out.ClaimedAmount, out.FallAmount, out.OwnerTotal = &v.ClaimedAmount, &v.FallAmount, &v.OwnerTotal
	}
	for _, pc := range v.Pieces {
		piece := &v1.BundlePiece{SpecId: pc.SpecID, Total: safeIntToInt32(pc.Total), Unclaimed: safeIntToInt32(pc.Unclaimed)}
		for _, sh := range pc.Shares {
			piece.Shares = append(piece.Shares, &v1.BundleShare{
				Person: toProtoBundlePerson(sh.Person), Quantity: safeIntToInt32(sh.Quantity), Fallback: sh.Fallback,
				OrderItemId: sh.ItemID, Status: toProtoOrderItemStatus(sh.Status), UnitPrice: sh.UnitPrice, Amount: sh.Amount,
			})
		}
		out.Pieces = append(out.Pieces, piece)
	}
	return out
}
