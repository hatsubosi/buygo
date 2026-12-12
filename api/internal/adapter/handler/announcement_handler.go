package handler

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/announcement"
	"github.com/hatsubosi/buygo/api/internal/service"
)

var errAnnouncementsNotConfigured = connect.NewError(connect.CodeUnimplemented, errors.New("announcements are not configured"))

// announcementTimes reads starts_at and ends_at. A missing starts_at becomes
// the zero time (the service says it is required); a timestamp outside the
// range protobuf allows is InvalidArgument.
func announcementTimes(starts, ends *timestamppb.Timestamp) (time.Time, *time.Time, error) {
	var start time.Time
	if starts != nil {
		if err := starts.CheckValid(); err != nil {
			return time.Time{}, nil, connect.NewError(connect.CodeInvalidArgument, errors.New("starts_at is not a valid timestamp"))
		}
		start = starts.AsTime()
	}
	var end *time.Time
	if ends != nil {
		if err := ends.CheckValid(); err != nil {
			return time.Time{}, nil, connect.NewError(connect.CodeInvalidArgument, errors.New("ends_at is not a valid timestamp"))
		}
		t := ends.AsTime()
		end = &t
	}
	return start, end, nil
}

func (h *UserHandler) ListAnnouncements(ctx context.Context, req *connect.Request[v1.ListAnnouncementsRequest]) (*connect.Response[v1.ListAnnouncementsResponse], error) {
	if h.announcements == nil {
		return nil, errAnnouncementsNotConfigured
	}
	q := service.ListAnnouncementsQuery{IncludeInactive: req.Msg.IncludeInactive}
	if p := req.Msg.Page; p != nil {
		q.Limit, q.Offset = int(p.Limit), int(p.Offset)
	}
	list, total, err := h.announcements.List(ctx, q)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.Announcement, 0, len(list))
	for _, a := range list {
		out = append(out, toProtoAnnouncement(a))
	}
	return connect.NewResponse(&v1.ListAnnouncementsResponse{Announcements: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *UserHandler) CreateAnnouncement(ctx context.Context, req *connect.Request[v1.CreateAnnouncementRequest]) (*connect.Response[v1.CreateAnnouncementResponse], error) {
	if h.announcements == nil {
		return nil, errAnnouncementsNotConfigured
	}
	start, end, err := announcementTimes(req.Msg.StartsAt, req.Msg.EndsAt)
	if err != nil {
		return nil, err
	}
	a, err := h.announcements.Create(ctx, service.AnnouncementInput{
		Title: req.Msg.Title, Body: req.Msg.Body, Pinned: req.Msg.Pinned, StartsAt: start, EndsAt: end,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateAnnouncementResponse{Announcement: toProtoAnnouncement(a)}), nil
}

func (h *UserHandler) UpdateAnnouncement(ctx context.Context, req *connect.Request[v1.UpdateAnnouncementRequest]) (*connect.Response[v1.UpdateAnnouncementResponse], error) {
	if h.announcements == nil {
		return nil, errAnnouncementsNotConfigured
	}
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	start, end, err := announcementTimes(req.Msg.StartsAt, req.Msg.EndsAt)
	if err != nil {
		return nil, err
	}
	a, err := h.announcements.Update(ctx, req.Msg.Id, service.AnnouncementInput{
		Title: req.Msg.Title, Body: req.Msg.Body, Pinned: req.Msg.Pinned, StartsAt: start, EndsAt: end,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateAnnouncementResponse{Announcement: toProtoAnnouncement(a)}), nil
}

func (h *UserHandler) DeleteAnnouncement(ctx context.Context, req *connect.Request[v1.DeleteAnnouncementRequest]) (*connect.Response[v1.DeleteAnnouncementResponse], error) {
	if h.announcements == nil {
		return nil, errAnnouncementsNotConfigured
	}
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := h.announcements.Delete(ctx, req.Msg.Id); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteAnnouncementResponse{}), nil
}

func toProtoAnnouncement(a *announcement.Announcement) *v1.Announcement {
	out := &v1.Announcement{
		Id: a.ID, Title: a.Title, Body: a.Body, Pinned: a.Pinned,
		StartsAt: timestamppb.New(a.StartsAt), CreatedAt: timestamppb.New(a.CreatedAt),
	}
	if a.EndsAt != nil {
		out.EndsAt = timestamppb.New(*a.EndsAt)
	}
	return out
}
