package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// MaxUploadsPerDay is how many upload URLs one person gets in any 24 hours
// (UP-01).
const MaxUploadsPerDay = 100

const uploadWindow = 24 * time.Hour

// UploadService hands out upload URLs for images (A-16b).
type UploadService struct {
	store   image.Store // nil: uploads disabled
	base    image.PublicBase
	manages managesAnythingChecker
	now     func() time.Time
	quota   *uploadQuota
}

// NewUploadService creates the service. A nil store disables uploads:
// CreateImageUpload then answers FailedPrecondition (A-13, development
// without the storage settings). manages answers whether a user runs any
// group buy or event.
func NewUploadService(store image.Store, base image.PublicBase, manages managesAnythingChecker, now func() time.Time) *UploadService {
	return &UploadService{store: store, base: base, manages: manages, now: now, quota: newUploadQuota()}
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
	if !s.quota.take(userID, now) {
		return nil, exhausted("今天的上傳次數已達上限")
	}

	key := image.NewKey(purpose, userID, uuid.NewString(), ext)
	url, err := s.store.PresignPut(ctx, key, contentType, size, image.UploadURLLifetime)
	if err != nil {
		s.quota.giveBack(userID, now)
		return nil, unavailableStorage(err)
	}
	return &ImageUpload{UploadURL: url, Key: key, PublicURL: s.base.URL(key, "")}, nil
}

// uploadQuota counts upload URLs per person over the last 24 hours, in
// memory (A-16b): the count starts over when the API restarts, and it only
// holds for a single API process.
type uploadQuota struct {
	mu        sync.Mutex
	times     map[string][]time.Time // per user, oldest first; never empty
	lastSweep time.Time
}

func newUploadQuota() *uploadQuota {
	return &uploadQuota{times: map[string][]time.Time{}}
}

// take records one more URL for userID at now, unless the user already has
// MaxUploadsPerDay within the 24 hours before now. A URL given exactly 24
// hours ago no longer counts. The check and the record share one lock, so
// requests at the same moment cannot pass the limit together.
func (q *uploadQuota) take(userID string, now time.Time) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	cutoff := now.Add(-uploadWindow)
	q.sweep(now, cutoff)
	times := q.times[userID]
	i := 0
	for i < len(times) && !times[i].After(cutoff) {
		i++
	}
	times = times[i:]
	if len(times) >= MaxUploadsPerDay {
		q.times[userID] = times
		return false
	}
	q.times[userID] = append(times, now)
	return true
}

// giveBack undoes a take at now whose URL could not be made.
func (q *uploadQuota) giveBack(userID string, now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	times := q.times[userID]
	for i := len(times) - 1; i >= 0; i-- {
		if times[i].Equal(now) {
			times = append(times[:i], times[i+1:]...)
			break
		}
	}
	if len(times) == 0 {
		delete(q.times, userID)
		return
	}
	q.times[userID] = times
}

// exhausted is a limit reached, with the message the user sees.
func exhausted(msg string) error {
	return fmt.Errorf("%w: %s", ErrResourceExhausted, msg)
}

// sweep forgets, at most once an hour, the people whose every URL is older
// than cutoff, so the map does not keep everyone who ever uploaded.
func (q *uploadQuota) sweep(now, cutoff time.Time) {
	if now.Sub(q.lastSweep) < time.Hour {
		return
	}
	q.lastSweep = now
	for id, times := range q.times {
		if !times[len(times)-1].After(cutoff) {
			delete(q.times, id)
		}
	}
}

// size is how many people the quota remembers.
func (q *uploadQuota) size() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.times)
}
