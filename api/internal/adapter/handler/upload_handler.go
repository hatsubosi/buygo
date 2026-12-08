package handler

import (
	"context"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// imageUploader is what UploadHandler needs from the service layer.
type imageUploader interface {
	CreateImageUpload(ctx context.Context, purpose image.Purpose, contentType string, size int64) (*service.ImageUpload, error)
}

// UploadHandler serves the upload RPCs.
type UploadHandler struct {
	svc imageUploader
}

func NewUploadHandler(svc imageUploader) *UploadHandler {
	return &UploadHandler{svc: svc}
}

var _ buygov1connect.UploadServiceHandler = (*UploadHandler)(nil)

func (h *UploadHandler) CreateImageUpload(ctx context.Context, req *connect.Request[v1.CreateImageUploadRequest]) (*connect.Response[v1.CreateImageUploadResponse], error) {
	up, err := h.svc.CreateImageUpload(ctx, fromProtoImagePurpose(req.Msg.Purpose), req.Msg.ContentType, req.Msg.SizeBytes)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateImageUploadResponse{
		UploadUrl: up.UploadURL,
		ImageKey:  up.Key,
		PublicUrl: up.PublicURL,
	}), nil
}

// fromProtoImagePurpose is the purpose of an upload; unspecified or unknown
// values give "", which the service refuses.
func fromProtoImagePurpose(p v1.ImagePurpose) image.Purpose {
	switch p {
	case v1.ImagePurpose_IMAGE_PURPOSE_COVER:
		return image.PurposeCover
	case v1.ImagePurpose_IMAGE_PURPOSE_PRODUCT:
		return image.PurposeProduct
	case v1.ImagePurpose_IMAGE_PURPOSE_SPEC:
		return image.PurposeSpec
	}
	return ""
}
