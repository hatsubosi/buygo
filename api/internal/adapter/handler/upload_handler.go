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
	MayUpload(ctx context.Context) error
	HasRoom(ctx context.Context) error
	UploadImage(ctx context.Context, purpose image.Purpose, file []byte) (*service.UploadedImage, error)
}

// UploadHandler serves the upload RPCs.
type UploadHandler struct {
	svc imageUploader
}

func NewUploadHandler(svc imageUploader) *UploadHandler {
	return &UploadHandler{svc: svc}
}

var _ buygov1connect.UploadServiceHandler = (*UploadHandler)(nil)

// MayUpload is the Connect error for a caller who may not upload now, nil for
// one who may; the server asks before it reads the request. Permission is
// answered first, so someone who may not upload hears nothing about the
// count; then the count, read-only (UploadImage takes the unit).
func (h *UploadHandler) MayUpload(ctx context.Context) error {
	if err := h.svc.MayUpload(ctx); err != nil {
		return mapError(err)
	}
	return mapError(h.svc.HasRoom(ctx))
}

func (h *UploadHandler) UploadImage(ctx context.Context, req *connect.Request[v1.UploadImageRequest]) (*connect.Response[v1.UploadImageResponse], error) {
	up, err := h.svc.UploadImage(ctx, fromProtoImagePurpose(req.Msg.Purpose), req.Msg.Image)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UploadImageResponse{ImageKey: up.Key, PublicUrl: up.PublicURL}), nil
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
