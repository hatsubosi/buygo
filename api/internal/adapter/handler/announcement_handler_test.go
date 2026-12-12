package handler

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestUserHandler_Announcements(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(userHandlerT0)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	userSvc := service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now)
	h := NewUserHandler(userSvc, WithAnnouncements(service.NewAnnouncementService(postgres.NewAnnouncementRepository(db), clk.Now)))
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))
	member := fixtures.AuthContext(fixtures.User(t, db, "member-1", user.RoleUser))
	guest := context.Background()

	ts := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(userHandlerT0.Add(d)) }
	create := func(ctx context.Context, req *v1.CreateAnnouncementRequest) (*v1.Announcement, error) {
		resp, err := h.CreateAnnouncement(ctx, connect.NewRequest(req))
		if err != nil {
			return nil, err
		}
		return resp.Msg.Announcement, nil
	}

	t.Run("Create returns every field", func(t *testing.T) {
		a, err := create(admin, &v1.CreateAnnouncementRequest{
			Title: " 公告 ", Body: "第一行\n第二行", Pinned: true, StartsAt: ts(-time.Hour), EndsAt: ts(time.Hour),
		})
		require.NoError(t, err)
		assert.NotEmpty(t, a.Id)
		assert.Equal(t, "公告", a.Title)
		assert.Equal(t, "第一行\n第二行", a.Body)
		assert.True(t, a.Pinned)
		assert.True(t, a.StartsAt.AsTime().Equal(userHandlerT0.Add(-time.Hour)))
		assert.True(t, a.EndsAt.AsTime().Equal(userHandlerT0.Add(time.Hour)))
		assert.True(t, a.CreatedAt.AsTime().Equal(userHandlerT0))
	})
	t.Run("a missing end stays unset", func(t *testing.T) {
		a, err := create(admin, &v1.CreateAnnouncementRequest{Title: "no end", StartsAt: ts(-2 * time.Hour)})
		require.NoError(t, err)
		assert.Nil(t, a.EndsAt)
	})
	t.Run("InvalidArgument cases", func(t *testing.T) {
		for name, req := range map[string]*v1.CreateAnnouncementRequest{
			"no title":         {StartsAt: ts(0)},
			"no start":         {Title: "x"},
			"end == start":     {Title: "x", StartsAt: ts(0), EndsAt: ts(0)},
			"title too long":   {Title: strings.Repeat("字", 101), StartsAt: ts(0)},
			"body too long":    {Title: "x", Body: strings.Repeat("字", 5001), StartsAt: ts(0)},
			"invalid start":    {Title: "x", StartsAt: &timestamppb.Timestamp{Seconds: 1 << 40}},
			"invalid end":      {Title: "x", StartsAt: ts(0), EndsAt: &timestamppb.Timestamp{Seconds: -1 << 40}},
			"invalid nanos":    {Title: "x", StartsAt: &timestamppb.Timestamp{Seconds: 1, Nanos: 2_000_000_000}},
			"whitespace title": {Title: "   ", StartsAt: ts(0)},
		} {
			_, err := create(admin, req)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), name)
		}
	})
	t.Run("who may write", func(t *testing.T) {
		_, err := create(guest, &v1.CreateAnnouncementRequest{Title: "x", StartsAt: ts(0)})
		assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		_, err = create(member, &v1.CreateAnnouncementRequest{Title: "x", StartsAt: ts(0)})
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = h.UpdateAnnouncement(member, connect.NewRequest(&v1.UpdateAnnouncementRequest{Id: fixtures.ID("x"), Title: "x", StartsAt: ts(0)}))
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		_, err = h.DeleteAnnouncement(guest, connect.NewRequest(&v1.DeleteAnnouncementRequest{Id: fixtures.ID("x")}))
		assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	})
	t.Run("Update and Delete: ids", func(t *testing.T) {
		a, err := create(admin, &v1.CreateAnnouncementRequest{Title: "to edit", StartsAt: ts(-time.Hour)})
		require.NoError(t, err)

		resp, err := h.UpdateAnnouncement(admin, connect.NewRequest(&v1.UpdateAnnouncementRequest{
			Id: a.Id, Title: "edited", Body: "b", Pinned: true, StartsAt: ts(-30 * time.Minute), EndsAt: ts(time.Hour),
		}))
		require.NoError(t, err)
		assert.Equal(t, a.Id, resp.Msg.Announcement.Id)
		assert.Equal(t, "edited", resp.Msg.Announcement.Title)
		assert.True(t, resp.Msg.Announcement.Pinned)
		assert.True(t, resp.Msg.Announcement.CreatedAt.AsTime().Equal(a.CreatedAt.AsTime()))

		valid := &v1.UpdateAnnouncementRequest{Title: "x", StartsAt: ts(0)}
		for name, id := range map[string]string{"not a uuid": "nope", "empty": "", "unknown uuid": fixtures.ID("unknown")} {
			valid.Id = id
			_, err = h.UpdateAnnouncement(admin, connect.NewRequest(valid))
			assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "update "+name)
			_, err = h.DeleteAnnouncement(admin, connect.NewRequest(&v1.DeleteAnnouncementRequest{Id: id}))
			assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "delete "+name)
		}
		valid.Id = a.Id
		valid.Title = ""
		_, err = h.UpdateAnnouncement(admin, connect.NewRequest(valid))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		valid.Title, valid.StartsAt = "x", &timestamppb.Timestamp{Seconds: 1 << 40}
		_, err = h.UpdateAnnouncement(admin, connect.NewRequest(valid))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "invalid timestamp")

		_, err = h.DeleteAnnouncement(admin, connect.NewRequest(&v1.DeleteAnnouncementRequest{Id: a.Id}))
		require.NoError(t, err)
		_, err = h.DeleteAnnouncement(admin, connect.NewRequest(&v1.DeleteAnnouncementRequest{Id: a.Id}))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})
	t.Run("List: visibility, paging and total", func(t *testing.T) {
		_, err := create(admin, &v1.CreateAnnouncementRequest{Title: "later", StartsAt: ts(time.Hour)})
		require.NoError(t, err)
		list := func(ctx context.Context, req *v1.ListAnnouncementsRequest) *v1.ListAnnouncementsResponse {
			resp, err := h.ListAnnouncements(ctx, connect.NewRequest(req))
			require.NoError(t, err)
			return resp.Msg
		}
		active := list(guest, &v1.ListAnnouncementsRequest{})
		assert.Equal(t, int32(len(active.Announcements)), active.PageInfo.Total)
		for _, a := range active.Announcements {
			assert.NotEqual(t, "later", a.Title)
		}
		assert.Equal(t, active.PageInfo.Total, list(member, &v1.ListAnnouncementsRequest{IncludeInactive: true}).PageInfo.Total, "ignored for a member")
		all := list(admin, &v1.ListAnnouncementsRequest{IncludeInactive: true})
		assert.Equal(t, active.PageInfo.Total+1, all.PageInfo.Total)

		paged := list(guest, &v1.ListAnnouncementsRequest{Page: &v1.Page{Limit: 1, Offset: 1}})
		require.Len(t, paged.Announcements, 1)
		assert.Equal(t, active.Announcements[1].Id, paged.Announcements[0].Id)
		assert.Equal(t, active.PageInfo.Total, paged.PageInfo.Total)

		_, err = h.ListAnnouncements(guest, connect.NewRequest(&v1.ListAnnouncementsRequest{Page: &v1.Page{Offset: -1}}))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("without the announcement service the RPCs are Unimplemented", func(t *testing.T) {
		bare := NewUserHandler(userSvc)
		_, err := bare.ListAnnouncements(guest, connect.NewRequest(&v1.ListAnnouncementsRequest{}))
		assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
		_, err = bare.CreateAnnouncement(admin, connect.NewRequest(&v1.CreateAnnouncementRequest{}))
		assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
		_, err = bare.UpdateAnnouncement(admin, connect.NewRequest(&v1.UpdateAnnouncementRequest{}))
		assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
		_, err = bare.DeleteAnnouncement(admin, connect.NewRequest(&v1.DeleteAnnouncementRequest{}))
		assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
	})
}
