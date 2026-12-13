package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
)

// Group buy lists page with Page{limit, offset} and report the total
// (common.proto); a page past the end is empty, not an error; a negative
// limit or offset is InvalidArgument (PG-01).
func TestGroupBuyHandler_ListGroupBuys_PaginationContract(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	for range 3 {
		setGBStatus(t, db, createGBProto(t, h, ctx, settingsProto()).Id, "open")
	}
	list := func(page *v1.Page) *v1.ListGroupBuysResponse {
		t.Helper()
		resp, err := h.ListGroupBuys(context.Background(), connect.NewRequest(&v1.ListGroupBuysRequest{Page: page}))
		if err != nil {
			t.Fatalf("ListGroupBuys(%v): %v", page, err)
		}
		return resp.Msg
	}
	for _, c := range []struct {
		page *v1.Page
		want int
	}{
		{&v1.Page{Limit: 2}, 2},
		{&v1.Page{Limit: 2, Offset: 2}, 1},
		{&v1.Page{Limit: 2, Offset: 100}, 0},
		{nil, 3},
	} {
		got := list(c.page)
		if len(got.GroupBuys) != c.want || got.PageInfo.GetTotal() != 3 {
			t.Errorf("page %v: %d rows, total %d; want %d rows, total 3", c.page, len(got.GroupBuys), got.PageInfo.GetTotal(), c.want)
		}
	}
	for _, page := range []*v1.Page{{Limit: -1}, {Offset: -1}, {Limit: -1, Offset: -5}} {
		_, err := h.ListGroupBuys(context.Background(), connect.NewRequest(&v1.ListGroupBuysRequest{Page: page}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("page %v: code %v, want InvalidArgument", page, connect.CodeOf(err))
		}
	}
}
