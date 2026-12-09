package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// GroupBuyOption configures a GroupBuyService.
type GroupBuyOption func(*GroupBuyService)

// WithImageStore lets the service check attached image keys against
// storage (A-16b). Without it a new key is refused: uploads are disabled.
func WithImageStore(store image.Store) GroupBuyOption {
	return func(s *GroupBuyService) { s.images = store }
}

// errUploadsDisabled is a changed key's answer when no storage is set up.
var errUploadsDisabled = errors.New("圖片上傳未啟用")

// imageCheck answers whether the image keys of one request may be attached
// (A-16b). Storage is asked before the transaction, so no lock waits on the
// network; the check inside the transaction, which knows the stored keys,
// uses those answers only for keys that changed, and the objects it refused
// are deleted after the request.
type imageCheck struct {
	userID string
	stat   map[string]error // the storage answer per key; nil = acceptable
	bad    map[string]bool  // refused keys whose object must go
}

// maxImageChecks bounds how many distinct keys one request may have
// checked against storage; maxParallelChecks how many HEADs run at once.
const (
	maxImageChecks    = 300
	maxParallelChecks = 8
)

// unavailableStorage is the answer when storage cannot be reached; the
// cause is logged, not sent to the client.
func unavailableStorage(cause error) error {
	slog.Error("Image storage did not answer", "error", cause)
	return fmt.Errorf("%w: 圖片儲存服務暫時無法使用，請稍後再試", ErrUnavailable)
}

// checkImages asks storage about every key the caller could be attaching:
// those in the upload format that the caller uploaded. A key in any other
// shape needs no answer: if it changed, the format check refuses it, and if
// it did not, it is not checked.
//
// Storage is asked only for callers who run something (organizers,
// sysadmins, managers): anyone else is refused before any key is checked,
// so they cannot make the server send storage requests. At most
// maxImageChecks keys, maxParallelChecks at a time. Storage failing to
// answer (not "no such object") fails the request with ErrUnavailable.
func (s *GroupBuyService) checkImages(ctx context.Context, userID string, role user.Role, keys []imageKeyUse) (*imageCheck, error) {
	return checkImageKeys(ctx, s.images, s.repo, userID, role, keys)
}

// checkImageKeys is checkImages for any service: store may be nil (uploads
// disabled); m answers whether the caller runs anything.
func checkImageKeys(ctx context.Context, store image.Store, m managesAnythingChecker, userID string, role user.Role, keys []imageKeyUse) (*imageCheck, error) {
	c := &imageCheck{userID: userID, stat: map[string]error{}, bad: map[string]bool{}}
	var todo []string
	for _, k := range keys {
		if k.key == "" || !image.Owned(k.key, k.purpose, userID) {
			continue
		}
		if _, seen := c.stat[k.key]; seen {
			continue
		}
		c.stat[k.key] = nil
		todo = append(todo, k.key)
	}
	if len(todo) == 0 {
		return c, nil
	}
	if len(todo) > maxImageChecks {
		return nil, invalid("一次最多掛 %d 張新圖片", maxImageChecks)
	}
	manages, err := canManageAnything(ctx, m, userID, role)
	if err != nil {
		return nil, err
	}
	if !manages {
		// The write is refused inside the transaction before any key is
		// looked at; no answers are needed.
		clear(c.stat)
		return c, nil
	}

	answers := make([]error, len(todo))
	sem := make(chan struct{}, maxParallelChecks)
	var wg sync.WaitGroup
	for i, key := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			answers[i] = statImage(ctx, store, key)
		}()
	}
	wg.Wait()
	for i, key := range todo {
		err := answers[i]
		if err != nil && !errors.Is(err, errUploadsDisabled) && !errors.Is(err, errBadImage) {
			return nil, unavailableStorage(err)
		}
		c.stat[key] = err
	}
	return c, nil
}

// errBadImage marks a stored object that is missing or not an acceptable
// image; any other error from storage is passed on as it is.
var errBadImage = errors.New("bad image")

func statImage(ctx context.Context, store image.Store, key string) error {
	if store == nil {
		return errUploadsDisabled
	}
	obj, err := store.Stat(ctx, key)
	switch {
	case errors.Is(err, image.ErrNotFound):
		return errBadImage
	case err != nil:
		return err
	case !image.Allowed(obj.ContentType, obj.Size):
		return errBadImage
	}
	return nil
}

// imageKeyUse is a key of a request and the place it goes.
type imageKeyUse struct {
	key     string
	purpose image.Purpose
}

// check is the A-16b check of one key: unchanged → fine; else it must be
// the caller's upload for purpose, and storage must have said yes. field
// names the key in the message.
func (c *imageCheck) check(field string, purpose image.Purpose, key, old string) error {
	if key == "" || key == old {
		return nil
	}
	if !image.Owned(key, purpose, c.userID) {
		return invalid("%s 不是你上傳的圖片", field)
	}
	err, asked := c.stat[key]
	switch {
	case !asked:
		// checkImages asks about every owned key of a caller who runs
		// something, and anyone else is refused before keys are checked.
		return errors.New("image key was not checked against storage: " + key)
	case err == nil:
		return nil
	case errors.Is(err, errUploadsDisabled):
		return invalid("%s：%s", field, errUploadsDisabled.Error())
	default: // errBadImage, the only other answer checkImages keeps
		c.bad[key] = true
		return invalid("%s 的圖片不存在，或不是 2 MiB 以內的 JPEG、PNG、WebP", field)
	}
}

// dropBad deletes the objects check refused for being missing, too big or
// of the wrong type. A failed delete is only logged: the request's answer
// does not change.
func (s *GroupBuyService) dropBad(ctx context.Context, c *imageCheck) {
	dropBadImages(ctx, s.images, c)
}

func dropBadImages(ctx context.Context, store image.Store, c *imageCheck) {
	if store == nil {
		return
	}
	for key := range c.bad {
		if err := store.Delete(context.WithoutCancel(ctx), key); err != nil {
			slog.Warn("Deleting a refused image failed", "key", key, "error", err)
		}
	}
}

// productImageKeys lists the keys a product input could attach.
func productImageKeys(in ProductInput) []imageKeyUse {
	keys := []imageKeyUse{{in.ImageKey, image.PurposeProduct}}
	for _, sp := range in.Specs {
		keys = append(keys, imageKeyUse{sp.ImageKey, image.PurposeSpec})
	}
	return keys
}
