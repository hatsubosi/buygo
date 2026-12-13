package handler

import (
	"errors"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
)

// pageOf reads a request's Page (PG-01): a negative limit or offset is
// InvalidArgument. The service applies the default of 50 and the cap of 200
// (pageBounds).
func pageOf(p *v1.Page) (limit, offset int, err error) {
	if p == nil {
		return 0, 0, nil
	}
	if p.Limit < 0 || p.Offset < 0 {
		return 0, 0, connect.NewError(connect.CodeInvalidArgument, errors.New("page: limit and offset must not be negative"))
	}
	return int(p.Limit), int(p.Offset), nil
}
