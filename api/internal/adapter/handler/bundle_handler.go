package handler

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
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
