package handler

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// fakeUploader records the request and answers with err or a fixed upload.
type fakeUploader struct {
	purpose     image.Purpose
	contentType string
	size        int64
	err         error
}

func (f *fakeUploader) CreateImageUpload(_ context.Context, purpose image.Purpose, contentType string, size int64) (*service.ImageUpload, error) {
	f.purpose, f.contentType, f.size = purpose, contentType, size
	if f.err != nil {
		return nil, f.err
	}
	return &service.ImageUpload{UploadURL: "https://s3.test/put", Key: "cover/k.png", PublicURL: "https://img.test/cover/k.png"}, nil
}

func TestUploadHandler_CreateImageUpload(t *testing.T) {
	f := &fakeUploader{}
	h := NewUploadHandler(f)
	for proto, want := range map[v1.ImagePurpose]image.Purpose{
		v1.ImagePurpose_IMAGE_PURPOSE_COVER:       image.PurposeCover,
		v1.ImagePurpose_IMAGE_PURPOSE_PRODUCT:     image.PurposeProduct,
		v1.ImagePurpose_IMAGE_PURPOSE_SPEC:        image.PurposeSpec,
		v1.ImagePurpose_IMAGE_PURPOSE_UNSPECIFIED: "",
		v1.ImagePurpose(42):                       "",
	} {
		resp, err := h.CreateImageUpload(context.Background(), connect.NewRequest(&v1.CreateImageUploadRequest{
			Purpose: proto, ContentType: "image/png", SizeBytes: 1234,
		}))
		require.NoError(t, err)
		assert.Equal(t, want, f.purpose, proto.String())
		assert.Equal(t, "image/png", f.contentType)
		assert.Equal(t, int64(1234), f.size)
		assert.Equal(t, "https://s3.test/put", resp.Msg.UploadUrl)
		assert.Equal(t, "cover/k.png", resp.Msg.ImageKey)
		assert.Equal(t, "https://img.test/cover/k.png", resp.Msg.PublicUrl)
	}

	for want, err := range map[connect.Code]error{
		connect.CodeUnauthenticated:    service.ErrUnauthorized,
		connect.CodePermissionDenied:   service.ErrPermissionDenied,
		connect.CodeInvalidArgument:    service.ErrInvalidArgument,
		connect.CodeFailedPrecondition: service.ErrFailedPrecondition,
		connect.CodeResourceExhausted:  errors.Join(service.ErrResourceExhausted, errors.New("今天的上傳次數已達上限")),
		connect.CodeUnavailable:        errors.Join(service.ErrUnavailable, errors.New("圖片儲存服務暫時無法使用")),
		connect.CodeInternal:           errors.New("storage down"),
	} {
		f.err = err
		_, got := h.CreateImageUpload(context.Background(), connect.NewRequest(&v1.CreateImageUploadRequest{}))
		assert.Equal(t, want, codeOf(got), err.Error())
	}
}
