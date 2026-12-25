package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// Making the JPEG copies of covers that have none (PV-10): those uploaded
// before copies were made, those whose copy failed, and those whose copy or
// row is gone. It shares the lock of pruning, which decides from a listing
// that this command's writes would make stale.

// What makes a run of the making command fail.
var (
	// ErrPreviewsRefused: nothing was changed, because the run could not be
	// trusted.
	ErrPreviewsRefused = errors.New("make-previews refused to run")
	// ErrPreviewsIncomplete: something could not be processed.
	ErrPreviewsIncomplete = errors.New("make-previews did not finish everything")
)

// CoverCopier makes the JPEG copy of a cover from the picture the storage
// holds for it.
type CoverCopier interface {
	CopyOf(ctx context.Context, webp []byte) (*image.Copy, error)
}

// CopyRefs is what the database says about covers and their copies. Between
// Lock and its release the other methods use the connection that holds the
// lock.
type CopyRefs interface {
	Lock(ctx context.Context) (release func(), ok bool, err error)
	// CoverKeys is what the cover column of every group buy and event holds.
	CoverKeys(ctx context.Context) ([]string, error)
	// PreviewFileIDs is the file id of every copy recorded.
	PreviewFileIDs(ctx context.Context) ([]string, error)
	SaveCopy(ctx context.Context, fileID string, width, height int, at time.Time) error
	DeleteCopy(ctx context.Context, fileID string) error
}

// CopiesReport is what a run found and did.
type CopiesReport struct {
	Apply  bool
	Covers int // the covers in use, each once
	Have   int // with a row and a copy
	// Missing are those without a copy whose picture is not in the bucket.
	Missing []string
	ToMake  []string // without Apply
	Made    []string // with Apply
	Failed  []string // keys, and the file id of a row that could not be deleted
	// Gone are the rows with neither a picture nor a copy: deleted with
	// Apply, only counted without it.
	Gone int
}

// Text is the report for the person. It holds no setting of the storage or
// the database, and names at most pruneReportKeys keys.
func (r *CopiesReport) Text() string {
	var b strings.Builder
	made, keys, removed := "to make", r.ToMake, 0
	if r.Apply {
		b.WriteString("make-previews (--apply)\n")
		made, keys, removed = "made", r.Made, r.Gone
	} else {
		b.WriteString("make-previews (report only: nothing was changed; --apply acts)\n")
	}
	fmt.Fprintf(&b, "covers: %d, have one: %d, %s: %d, missing: %d, failed: %d, rows removed: %d\n",
		r.Covers, r.Have, made, len(keys), len(r.Missing), len(r.Failed), removed)
	if !r.Apply && r.Gone > 0 {
		fmt.Fprintf(&b, "rows --apply would remove: %d\n", r.Gone)
	}
	named, total := 0, 0
	for _, list := range []struct {
		name string
		keys []string
	}{{"failed", r.Failed}, {"missing", r.Missing}, {made, keys}} {
		total += len(list.keys)
		for _, k := range list.keys[:min(len(list.keys), pruneReportKeys-named)] {
			// %q: a key must not carry control characters into the terminal.
			fmt.Fprintf(&b, "  %s %q\n", list.name, k)
			named++
		}
	}
	if total > named {
		fmt.Fprintf(&b, "  and %d more\n", total-named)
	}
	return b.String()
}

// CoverCopies makes the copies that are wanting.
type CoverCopies struct {
	store PictureStore
	refs  CopyRefs
	maker CoverCopier
	now   func() time.Time
}

// NewCoverCopies builds it. A nil store (uploads are off) makes every run
// refuse.
func NewCoverCopies(store PictureStore, refs CopyRefs, maker CoverCopier, now func() time.Time) *CoverCopies {
	return &CoverCopies{store: store, refs: refs, maker: maker, now: now}
}

func refusePreviews(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrPreviewsRefused, fmt.Sprintf(format, args...))
}

// Run runs once; without apply it writes nothing. A nil report means the run
// was refused. A report can come with ErrPreviewsIncomplete.
func (c *CoverCopies) Run(ctx context.Context, apply bool) (*CopiesReport, error) {
	if c.store == nil {
		return nil, refusePreviews("image storage is not set up")
	}
	release, ok, err := c.refs.Lock(ctx)
	if err != nil {
		return nil, refusePreviews("cannot take the lock: %s", describeDB(err))
	}
	if !ok {
		return nil, refusePreviews("%s", picturesBusy)
	}
	defer release()
	// The database is read before the bucket is listed: an upload stores its
	// objects before its row and before anything can name its key, so what is
	// read here has its objects in the listing that follows.
	covers, err := c.refs.CoverKeys(ctx)
	if err != nil {
		return nil, refusePreviews("cannot read the covers: %s", describeDB(err))
	}
	rows, err := c.refs.PreviewFileIDs(ctx)
	if err != nil {
		return nil, refusePreviews("cannot read the copies recorded: %s", describeDB(err))
	}
	objects, err := c.store.List(ctx)
	if err != nil {
		return nil, refusePreviews("cannot list the bucket: %v", err)
	}

	report := &CopiesReport{Apply: apply}
	there := map[string]bool{}  // keys in their own place
	exists := map[string]bool{} // file ids of pictures and copies, in trash/ too
	hasRow := map[string]bool{}
	for _, o := range objects {
		there[o.Key] = true
		key := strings.TrimPrefix(o.Key, trashPrefix)
		if image.ValidCopyKey(key) || image.CopyKey(key) != "" {
			exists[image.FileID(key)] = true
		}
	}
	for _, id := range rows {
		hasRow[id] = true
		if exists[id] {
			continue
		}
		if apply && c.refs.DeleteCopy(ctx, id) != nil {
			report.Failed = append(report.Failed, id)
			continue
		}
		report.Gone++
	}

	slices.Sort(covers)
	for _, key := range slices.Compact(covers) {
		copyKey := image.CopyKey(key)
		if copyKey == "" {
			continue
		}
		report.Covers++
		switch {
		case hasRow[image.FileID(key)] && there[copyKey]:
			report.Have++
		case !there[key]:
			report.Missing = append(report.Missing, key)
		case !apply:
			report.ToMake = append(report.ToMake, key)
		default:
			switch err := c.make(ctx, key, copyKey); {
			case err == nil:
				report.Made = append(report.Made, key)
			case errors.Is(err, image.ErrNoObject): // gone since the listing
				report.Missing = append(report.Missing, key)
			default:
				report.Failed = append(report.Failed, key)
			}
		}
	}
	if len(report.Failed) > 0 {
		return report, fmt.Errorf("%w: %d failed", ErrPreviewsIncomplete, len(report.Failed))
	}
	return report, nil
}

// make stores the copy of the cover at key, checks that the store has all of
// it, and then writes its row. Its errors are not shown: Put's may name a
// setting of the storage.
func (c *CoverCopies) make(ctx context.Context, key, copyKey string) error {
	data, err := c.store.Get(ctx, key)
	if err != nil {
		return err
	}
	copied, err := c.maker.CopyOf(ctx, data)
	if err != nil {
		return err
	}
	if err := c.store.Put(ctx, copyKey, copied.Data); err != nil {
		return err
	}
	written, ok, err := c.store.Head(ctx, copyKey)
	if err != nil {
		return err
	}
	if !ok || written.Size != int64(len(copied.Data)) {
		return errors.New("the copy was not stored whole")
	}
	return c.refs.SaveCopy(ctx, image.FileID(key), copied.Width, copied.Height, c.now().UTC())
}
