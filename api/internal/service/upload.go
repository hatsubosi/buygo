package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// MaxUploadsPerDay is how many upload URLs one person gets in any 24 hours
// (UP-01).
const MaxUploadsPerDay = 100

// UploadWindow is the time MaxUploadsPerDay is counted over.
const UploadWindow = 24 * time.Hour

// UploadQuota counts upload URLs per person: MaxUploadsPerDay in any
// UploadWindow. The one in use counts in this process
// (internal/adapter/memory); one that API instances share can take its place.
type UploadQuota interface {
	// Take records one more for userID at now and reports whether the limit
	// allowed it. The check and the record are one step, also between requests
	// at the same moment.
	Take(ctx context.Context, userID string, now time.Time) (bool, error)
	// GiveBack undoes a Take of userID at now.
	GiveBack(ctx context.Context, userID string, now time.Time) error
}

// UploadService hands out upload URLs for images (A-16b).
type UploadService struct {
	store   image.Store // nil: uploads disabled
	base    image.PublicBase
	manages managesAnythingChecker
	now     func() time.Time
	quota   UploadQuota
}

// NewUploadService creates the service. A nil store disables uploads:
// CreateImageUpload then answers FailedPrecondition (A-13, development
// without the storage settings). manages answers whether a user runs any
// group buy or event; quota counts each person's uploads.
func NewUploadService(store image.Store, base image.PublicBase, manages managesAnythingChecker, quota UploadQuota, now func() time.Time) *UploadService {
	return &UploadService{store: store, base: base, manages: manages, now: now, quota: quota}
}

// ImageUpload is a granted upload: PUT the file to UploadURL, then attach
// Key; PublicURL is where it will be shown.
type ImageUpload struct {
	UploadURL string
	Key       string
	PublicURL string
}

// CreateImageUpload gives the caller a 5-minute URL to PUT one image of
// contentType and size to, and the key to attach afterwards. Organizers,
// sysadmins and anyone running a group buy or event may ask (UP-01), up to
// MaxUploadsPerDay in any 24 hours.
func (s *UploadService) CreateImageUpload(ctx context.Context, purpose image.Purpose, contentType string, size int64) (*ImageUpload, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	ok, err := canManageAnything(ctx, s.manages, userID, role)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrPermissionDenied
	}
	switch purpose {
	case image.PurposeCover, image.PurposeProduct, image.PurposeSpec:
	default:
		return nil, invalid("purpose 必填")
	}
	ext, ok := image.Extension(contentType)
	if !ok {
		return nil, invalid("content_type 只能是 image/jpeg、image/png、image/webp")
	}
	if size <= 0 || size > image.MaxBytes {
		return nil, invalid("size_bytes 必須大於 0、最多 2 MiB")
	}
	if s.store == nil {
		return nil, failed(errUploadsDisabled.Error())
	}
	now := s.now()
	ok, err = s.quota.Take(ctx, userID, now)
	if err != nil {
		slog.Error("Upload count did not answer", "error", err)
		return nil, fmt.Errorf("%w: 暫時無法上傳圖片，請稍後再試", ErrUnavailable)
	}
	if !ok {
		return nil, exhausted("今天的上傳次數已達上限")
	}

	key := image.NewKey(purpose, userID, uuid.NewString(), ext)
	url, err := s.store.PresignPut(ctx, key, contentType, size, image.UploadURLLifetime)
	if err != nil {
		// Also when the request was cancelled, which may be why it failed.
		if err := s.quota.GiveBack(context.WithoutCancel(ctx), userID, now); err != nil {
			slog.Error("Upload count was not given back", "error", err)
		}
		return nil, unavailableStorage(err)
	}
	return &ImageUpload{UploadURL: url, Key: key, PublicURL: s.base.URL(key, "")}, nil
}

// exhausted is a limit reached, with the message the user sees.
func exhausted(msg string) error {
	return fmt.Errorf("%w: %s", ErrResourceExhausted, msg)
}
