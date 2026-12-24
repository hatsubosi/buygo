package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/service"
)

func toProtoBundlesSeen(seen []domainerr.BundleSeen) []*v1.BundleSeen {
	var out []*v1.BundleSeen
	for _, s := range seen {
		p := &v1.BundleSeen{BundleId: s.BundleID, OwnerUserId: s.OwnerUserID, OwnerName: s.OwnerName,
			Settled: s.Settled, FallAmount: s.FallAmount}
		for _, f := range s.Fallen {
			p.Fallen = append(p.Fallen, &v1.FallenPiece{SpecId: f.SpecID, Quantity: safeIntToInt32(f.Quantity)})
		}
		out = append(out, p)
	}
	return out
}

// fromProtoBundleSeen is nil when nothing was sent; owner_name is ignored.
func fromProtoBundleSeen(s *v1.BundleSeen) *domainerr.BundleSeen {
	if s == nil {
		return nil
	}
	out := &domainerr.BundleSeen{BundleID: s.BundleId, OwnerUserID: s.OwnerUserId, Settled: s.Settled, FallAmount: s.FallAmount}
	for _, f := range s.Fallen {
		out.Fallen = append(out.Fallen, domainerr.FallenPiece{SpecID: f.SpecId, Quantity: int(f.Quantity)})
	}
	return out
}

// AdvanceBundles moves whole bundles to a later status (BD-32, BD-36).
func (h *GroupBuyHandler) AdvanceBundles(ctx context.Context, req *connect.Request[v1.AdvanceBundlesRequest]) (*connect.Response[v1.AdvanceBundlesResponse], error) {
	m := req.Msg
	if err := checkID(m.GroupBuyId); err != nil {
		return nil, err
	}
	in := service.AdvanceBundlesInput{GroupBuyID: m.GroupBuyId,
		From: fromProtoOrderItemStatus(m.FromStatus), To: fromProtoOrderItemStatus(m.ToStatus)}
	for _, b := range m.Bundles {
		if err := checkIDs(append([]string{b.GetBundleId()}, b.GetSpecIds()...)); err != nil {
			return nil, err
		}
		in.Bundles = append(in.Bundles, service.BundleAdvance{
			BundleID: strings.ToLower(b.GetBundleId()), SpecIDs: b.GetSpecIds(), Seen: fromProtoBundleSeen(b.GetSeen()),
		})
	}
	res, err := h.svc.AdvanceBundles(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AdvanceBundlesResponse{Moved: toProtoAllocations(res.Moved), Fallen: safeIntToInt32(res.Fallen)}), nil
}

// FailBundle fails one whole bundle (BD-38).
func (h *GroupBuyHandler) FailBundle(ctx context.Context, req *connect.Request[v1.FailBundleRequest]) (*connect.Response[v1.FailBundleResponse], error) {
	if err := checkID(req.Msg.BundleId); err != nil {
		return nil, err
	}
	view, err := h.svc.FailBundle(ctx, strings.ToLower(req.Msg.BundleId), req.Msg.ExpectedConfirmedShare)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.FailBundleResponse{Bundle: toProtoOpenBundle(view)}), nil
}
