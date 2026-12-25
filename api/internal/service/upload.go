package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// MaxUploadsPerDay is how many images one person may upload in any 24 hours
// (UP-01).
const MaxUploadsPerDay = 100

// msgUploadCountUsedUp is what a person at the limit is told.
const msgUploadCountUsedUp = "今天的上傳次數已達上限"

// UploadWindow is the time MaxUploadsPerDay is counted over.
const UploadWindow = 24 * time.Hour

// UploadQuota counts uploads per person: MaxUploadsPerDay in any
// UploadWindow. The one in use counts in this process
// (internal/adapter/memory); one that API instances share can take its place.
type UploadQuota interface {
	// Take records one more for userID at now and reports whether the limit
	// allowed it. The check and the record are one step, also between requests
	// at the same moment.
	Take(ctx context.Context, userID string, now time.Time) (bool, error)
	// GiveBack undoes a Take of userID at now.
	GiveBack(ctx context.Context, userID string, now time.Time) error
	// Full reports whether Take would refuse userID at now, and records
	// nothing. Only a question: another request may take the last unit
	// before this one's Take, and Take decides.
	Full(ctx context.Context, userID string, now time.Time) (bool, error)
}

// PictureCopies records which covers have a JPEG copy, by the uuid of the
// cover's file.
type PictureCopies interface {
	SaveCopy(ctx context.Context, fileID string, width, height int, at time.Time) error
}

// copyTimeout bounds storing the copy of a cover and writing its row,
// together: the upload holds its seat meanwhile (UP-03).
const copyTimeout = 5 * time.Second

// UploadService takes uploaded images (A-16b).
type UploadService struct {
	store   image.Store // nil: uploads disabled
	base    image.PublicBase
	convert image.Converter
	manages managesAnythingChecker
	now     func() time.Time
	quota   UploadQuota
	copies  PictureCopies
}

// NewUploadService creates the service. A nil store disables uploads:
// UploadImage then answers FailedPrecondition (A-13, development without the
// storage settings). manages answers whether a user runs any group buy or
// event; quota counts each person's uploads; copies records the covers that
// have a JPEG copy.
func NewUploadService(store image.Store, base image.PublicBase, convert image.Converter, manages managesAnythingChecker, quota UploadQuota, copies PictureCopies, now func() time.Time) *UploadService {
	return &UploadService{store: store, base: base, convert: convert, manages: manages, now: now, quota: quota, copies: copies}
}

// UploadedImage is a stored image: attach Key; PublicURL shows it.
type UploadedImage struct {
	Key       string
	PublicURL string
}

// MayUpload reports whether the caller may upload: organizers, sysadmins and
// anyone running a group buy or event (UP-01).
func (s *UploadService) MayUpload(ctx context.Context) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	ok, err := canManageAnything(ctx, s.manages, userID, role)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPermissionDenied
	}
	return nil
}

// HasRoom is the answer to "may this person still upload today" from the
// count alone, without taking a unit (A-16b: asked from the headers, before
// the body is read). ResourceExhausted when the count is used up. A count
// that does not answer is no refusal here: UploadImage's Take decides, and
// refuses Unavailable, so the two checks cannot disagree into a wrong
// "used up". Two requests can both pass HasRoom with one unit left; only
// the first Take succeeds.
func (s *UploadService) HasRoom(ctx context.Context) error {
	userID, _, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	full, err := s.quota.Full(ctx, userID, s.now())
	if err != nil {
		slog.Warn("Upload count did not answer to a question", "error", err)
		return nil
	}
	if full {
		return exhausted(msgUploadCountUsedUp)
	}
	return nil
}

// UploadImage converts file and stores it as a new object. Whoever MayUpload
// may, up to MaxUploadsPerDay in any 24 hours. A file refused before its
// pixels were unpacked does not count, nor does an image that could not be
// stored; one that failed after unpacking does (image.ErrUnpacked), or
// damaged files could keep the server at work without end.
func (s *UploadService) UploadImage(ctx context.Context, purpose image.Purpose, file []byte) (_ *UploadedImage, err error) {
	if err := s.MayUpload(ctx); err != nil {
		return nil, err
	}
	userID, _, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	switch purpose {
	case image.PurposeCover, image.PurposeProduct, image.PurposeSpec:
	default:
		return nil, invalid("purpose 必填")
	}
	if len(file) == 0 {
		return nil, invalid("沒有收到圖片")
	}
	if len(file) > image.MaxUploadBytes {
		return nil, invalid("圖片超過 10 MiB，請換一張")
	}
	if s.store == nil {
		return nil, failed(errUploadsDisabled.Error())
	}
	now := s.now()
	ok, err := s.quota.Take(ctx, userID, now)
	if err != nil {
		slog.Error("Upload count did not answer", "error", err)
		return nil, fmt.Errorf("%w: 暫時無法上傳圖片，請稍後再試", ErrUnavailable)
	}
	if !ok {
		return nil, exhausted(msgUploadCountUsedUp)
	}
	counts := false
	defer func() {
		if err == nil || counts {
			return
		}
		// Also when the request was cancelled, which may be why it failed.
		if qerr := s.quota.GiveBack(context.WithoutCancel(ctx), userID, now); qerr != nil {
			slog.Error("Upload count was not given back", "error", qerr)
		}
	}()

	var webp []byte
	var copied *image.Copy
	if purpose == image.PurposeCover {
		webp, copied, err = s.convert.ConvertCover(ctx, file)
	} else {
		webp, err = s.convert.Convert(ctx, file)
	}
	counts = errors.Is(err, image.ErrUnpacked)
	switch {
	case errors.Is(err, image.ErrUnreadable):
		return nil, invalid("讀不了這個檔案，請換一張 JPEG、PNG 或 WebP 圖片")
	case errors.Is(err, image.ErrTooLarge):
		return nil, invalid("圖片的長寬太大，請縮小後再上傳")
	case err != nil:
		return nil, err
	}
	key := image.NewKey(purpose, userID, uuid.NewString())
	if err := s.store.Put(ctx, key, webp); err != nil {
		return nil, unavailableStorage(err)
	}
	if copied != nil {
		s.storeCopy(ctx, key, copied)
	}
	return &UploadedImage{Key: key, PublicURL: s.base.URL(key, "")}, nil
}

// storeCopy stores the JPEG copy of the cover at key, then records it
// (PV-07). A failure is logged and the upload goes on without the copy.
func (s *UploadService) storeCopy(ctx context.Context, key string, copied *image.Copy) {
	ctx, cancel := context.WithTimeout(ctx, copyTimeout)
	defer cancel()
	if err := s.store.Put(ctx, image.CopyKey(key), copied.Data); err != nil {
		slog.Warn("The JPEG copy of a cover was not stored", "error", err)
		return
	}
	if err := s.copies.SaveCopy(ctx, image.FileID(key), copied.Width, copied.Height, s.now()); err != nil {
		slog.Warn("The JPEG copy of a cover was not recorded", "error", err)
	}
}

// exhausted is a limit reached, with the message the user sees.
func exhausted(msg string) error {
	return fmt.Errorf("%w: %s", ErrResourceExhausted, msg)
}
