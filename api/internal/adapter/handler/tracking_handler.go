package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// toProtoTrackingNumbers maps tracking numbers; none gives nil.
func toProtoTrackingNumbers(list []*groupbuy.TrackingNumber) []*v1.TrackingNumber {
	var out []*v1.TrackingNumber
	for _, n := range list {
		out = append(out, &v1.TrackingNumber{Id: n.ID, Number: n.Number, Note: n.Note, CreatedAt: timestamppb.New(n.CreatedAt)})
	}
	return out
}

func (h *GroupBuyHandler) AddTrackingNumber(ctx context.Context, req *connect.Request[v1.AddTrackingNumberRequest]) (*connect.Response[v1.AddTrackingNumberResponse], error) {
	m := req.Msg
	var target groupbuy.TrackingTarget
	switch t := m.Target.(type) {
	case *v1.AddTrackingNumberRequest_GroupBuyId:
		if err := checkID(t.GroupBuyId); err != nil {
			return nil, err
		}
		target.GroupBuyID = strings.ToLower(t.GroupBuyId)
	case *v1.AddTrackingNumberRequest_OrderId:
		if err := checkID(t.OrderId); err != nil {
			return nil, err
		}
		target.OrderID = strings.ToLower(t.OrderId)
	default:
		return nil, checkID("") // no target: the same NotFound a missing id gets
	}
	list, err := h.svc.AddTrackingNumber(ctx, target, m.Number, m.Note)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddTrackingNumberResponse{TrackingNumbers: toProtoTrackingNumbers(list)}), nil
}

func (h *GroupBuyHandler) UpdateTrackingNumber(ctx context.Context, req *connect.Request[v1.UpdateTrackingNumberRequest]) (*connect.Response[v1.UpdateTrackingNumberResponse], error) {
	m := req.Msg
	if err := checkID(m.TrackingNumberId); err != nil {
		return nil, err
	}
	list, err := h.svc.UpdateTrackingNumber(ctx, strings.ToLower(m.TrackingNumberId), m.Number, m.Note)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateTrackingNumberResponse{TrackingNumbers: toProtoTrackingNumbers(list)}), nil
}

func (h *GroupBuyHandler) DeleteTrackingNumber(ctx context.Context, req *connect.Request[v1.DeleteTrackingNumberRequest]) (*connect.Response[v1.DeleteTrackingNumberResponse], error) {
	if err := checkID(req.Msg.TrackingNumberId); err != nil {
		return nil, err
	}
	list, err := h.svc.DeleteTrackingNumber(ctx, strings.ToLower(req.Msg.TrackingNumberId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteTrackingNumberResponse{TrackingNumbers: toProtoTrackingNumbers(list)}), nil
}
