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
	purpose image.Purpose
	file    []byte
	err     error
	roomErr error // HasRoom's answer
}

func (f *fakeUploader) MayUpload(context.Context) error { return f.err }
func (f *fakeUploader) HasRoom(context.Context) error   { return f.roomErr }

func (f *fakeUploader) UploadImage(_ context.Context, purpose image.Purpose, file []byte) (*service.UploadedImage, error) {
	f.purpose, f.file = purpose, file
	if f.err != nil {
		return nil, f.err
	}
	return &service.UploadedImage{Key: "cover/k.webp", PublicURL: "https://img.test/cover/k.webp"}, nil
}

func TestUploadHandler_UploadImage(t *testing.T) {
	f := &fakeUploader{}
	h := NewUploadHandler(f)
	assert.NoError(t, h.MayUpload(context.Background()))
	for proto, want := range map[v1.ImagePurpose]image.Purpose{
		v1.ImagePurpose_IMAGE_PURPOSE_COVER:       image.PurposeCover,
		v1.ImagePurpose_IMAGE_PURPOSE_PRODUCT:     image.PurposeProduct,
		v1.ImagePurpose_IMAGE_PURPOSE_SPEC:        image.PurposeSpec,
		v1.ImagePurpose_IMAGE_PURPOSE_UNSPECIFIED: "",
		v1.ImagePurpose(42):                       "",
	} {
		resp, err := h.UploadImage(context.Background(), connect.NewRequest(&v1.UploadImageRequest{Purpose: proto, Image: []byte("file")}))
		require.NoError(t, err)
		assert.Equal(t, want, f.purpose, proto.String())
		assert.Equal(t, []byte("file"), f.file)
		assert.Equal(t, "cover/k.webp", resp.Msg.ImageKey)
		assert.Equal(t, "https://img.test/cover/k.webp", resp.Msg.PublicUrl)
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
		_, got := h.UploadImage(context.Background(), connect.NewRequest(&v1.UploadImageRequest{}))
		assert.Equal(t, want, codeOf(got), err.Error())
		assert.Equal(t, want, codeOf(h.MayUpload(context.Background())), err.Error())
	}
}

// TestRule_UP02_PermissionIsAnsweredBeforeTheCount: MayUpload tells the
// caller who may not upload so before it says anything about the count.
func TestRule_UP02_PermissionIsAnsweredBeforeTheCount(t *testing.T) {
	full := errors.Join(service.ErrResourceExhausted, errors.New("今天的上傳次數已達上限"))
	f := &fakeUploader{roomErr: full}
	h := NewUploadHandler(f)

	err := h.MayUpload(context.Background())
	assert.Equal(t, connect.CodeResourceExhausted, codeOf(err), "allowed but the count is used up")
	assert.Contains(t, err.Error(), "今天的上傳次數已達上限")

	f.err = service.ErrPermissionDenied
	assert.Equal(t, connect.CodePermissionDenied, codeOf(h.MayUpload(context.Background())), "not allowed: the count is not mentioned")
	f.err = service.ErrUnauthorized
	assert.Equal(t, connect.CodeUnauthenticated, codeOf(h.MayUpload(context.Background())))

	f.err, f.roomErr = nil, nil
	assert.NoError(t, h.MayUpload(context.Background()))
}
