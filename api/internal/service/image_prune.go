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

// Pruning pictures (UP-05 to UP-07). An unreferenced picture is first moved
// to trash/, and deleted only when it has been there long enough and a
// backup has succeeded long enough after the move. The time of the move is
// the trash object's own LastModified, so nothing is remembered between runs.
//
// The JPEG copy of a cover (PV-08, PV-09) goes with its picture: in each step
// the pictures are handled first, a copy is not moved while its picture is in
// place, and not deleted while its picture is in place or in trash/.
const (
	trashPrefix = "trash/"
	// pruneClockKey is the marker written to read the store's clock. It is
	// neither a picture's key nor a trashed one's, so no run touches it.
	pruneClockKey = "prune-clock"
	// pruneMinAge is how old an upload must be before it can be moved: a
	// form holding it may not have been saved yet.
	pruneMinAge = 48 * time.Hour
	// pruneTrashFor is how long a picture stays in trash/: how long a
	// mistake stays repairable.
	pruneTrashFor = 30 * 24 * time.Hour
	// pruneBackupAfter is how long after the move a backup must have
	// succeeded: dumps older than 14 days are deleted after a backup, so
	// then no dump from before the move is left.
	pruneBackupAfter = 15 * 24 * time.Hour
	// pruneMaxSkew is how far the store's clock may be from ours.
	pruneMaxSkew = 10 * time.Minute
	// pruneReportKeys caps how many keys of one kind the report names.
	pruneReportKeys = 20
	// picturesBusy is why prune-images and make-previews refuse when the lock
	// is taken.
	picturesBusy = "another prune-images is running, or make-previews"
)

// What makes a run of the pruning command fail.
var (
	// ErrPruneRefused: nothing was changed, because the run could not be
	// trusted.
	ErrPruneRefused = errors.New("prune-images refused to run")
	// ErrPruneSafetyStop: more than a fifth of the pictures were about to be
	// moved, so none was moved and none deleted.
	ErrPruneSafetyStop = errors.New("prune-images stopped: more than 20% of the pictures were about to be moved")
	// ErrPruneIncomplete: something could not be processed.
	ErrPruneIncomplete = errors.New("prune-images did not finish everything")
)

// PictureStore is the object storage as pruning sees it; s3store.Store has
// these methods. Errors of List, Head, Get and Delete name no setting of the
// storage. Put's may, so its text is never shown.
type PictureStore interface {
	// List returns every object, or an error; never a part of them.
	List(ctx context.Context) ([]image.Stored, error)
	// Head tells one object's size and time; ok is false when there is none.
	Head(ctx context.Context, key string) (object image.Stored, ok bool, err error)
	// Get reads an object; image.ErrNoObject when there is none.
	Get(ctx context.Context, key string) ([]byte, error)
	// Put writes an object as an upload does.
	Put(ctx context.Context, key string, data []byte) error
	// Delete removes an object; a key with no object is not an error.
	Delete(ctx context.Context, key string) error
}

// PictureRefs is what the database says about pictures.
type PictureRefs interface {
	// Lock keeps a second run out until release; ok is false when one is
	// already in.
	Lock(ctx context.Context) (release func(), ok bool, err error)
	// Snapshot is every reference as of one moment.
	Snapshot(ctx context.Context) (*image.References, error)
	// IsReferenced asks about one key, by the same rule as Snapshot.
	IsReferenced(ctx context.Context, key string) (bool, error)
}

// PruneOptions are the command's flags.
type PruneOptions struct {
	// Apply changes the storage; without it a run only reports.
	Apply bool
	// LastBackup is when the last successful database backup was made; zero
	// when not given, and then nothing is deleted.
	LastBackup time.Time
	// MaxMove, when above zero, moves at most that many, the oldest first,
	// and takes the place of the 20% stop: an operator has read the report.
	MaxMove int
}

// PruneList counts the objects of one kind and names the first of them.
type PruneList struct {
	Count int
	Keys  []string
}

func (l *PruneList) add(key string) {
	l.Count++
	if len(l.Keys) < pruneReportKeys {
		l.Keys = append(l.Keys, key)
	}
}

// PruneCopies counts the JPEG copies of covers. They are in none of the
// report's other counts; only one that failed is listed, under Failed.
type PruneCopies struct{ Live, Trash, Restored, Moved, Expired int }

// PruneReport is what a run found and did; without Apply, Restored, Moved
// and Expired, and those of Copies, are what it would do.
type PruneReport struct {
	Apply         bool
	Live          int // pictures in the listing, outside trash/
	Trash         int // pictures in trash/
	Unrecognised  PruneList
	Restored      PruneList
	Moved         PruneList
	Expired       PruneList
	SkippedRecent PruneList // unreferenced, too new to move
	Failed        PruneList
	Copies        PruneCopies
	SafetyStop    bool
	// OverFifth says that more than 20% of the live pictures are
	// unreferenced, also when --max-move lets the run go on.
	OverFifth bool
	MaxMove   int // as given to the run
	// NoExpire says why deleting from trash/ did not run; "" when it ran.
	NoExpire string
	// Notes are what else the person should know, such as why a run stopped.
	Notes []string
}

// Text is the report for the person. It holds no setting of the storage or
// the database.
func (r *PruneReport) Text() string {
	var b strings.Builder
	restored, moved, expired := "restored", "moved", "expired"
	if r.Apply {
		b.WriteString("prune-images (--apply)\n")
	} else {
		b.WriteString("prune-images (report only: nothing was changed; --apply acts)\n")
		b.WriteString("the clock marker and the clock check were skipped; ages are measured on this machine's clock\n")
		restored, moved, expired = "to restore", "to move", "to expire"
	}
	fmt.Fprintf(&b, "live: %d, trash: %d\n", r.Live, r.Trash)
	fmt.Fprintf(&b, "preview copies: live %d, trash %d, restored %d, moved %d, expired %d\n",
		r.Copies.Live, r.Copies.Trash, r.Copies.Restored, r.Copies.Moved, r.Copies.Expired)
	for _, kind := range []struct {
		name string
		list *PruneList
	}{
		{"unrecognised", &r.Unrecognised}, {restored, &r.Restored}, {moved, &r.Moved},
		{expired, &r.Expired}, {"skipped-recent", &r.SkippedRecent}, {"failed", &r.Failed},
	} {
		fmt.Fprintf(&b, "%s: %d\n", kind.name, kind.list.Count)
		for _, k := range kind.list.Keys {
			// %q: a name in the bucket must not carry control characters
			// into the terminal.
			fmt.Fprintf(&b, "  %q\n", k)
		}
		if more := kind.list.Count - len(kind.list.Keys); more > 0 {
			fmt.Fprintf(&b, "  and %d more\n", more)
		}
	}
	if r.SafetyStop {
		b.WriteString("more than 20% of the live pictures are unreferenced: --apply moves and deletes none of them. " +
			"A run without --apply lists them. Find out why; then --max-move N moves the N oldest\n")
	} else if r.OverFifth {
		b.WriteString("more than 20% of the live pictures are unreferenced: --max-move moves only the N oldest of them\n")
	}
	if r.SafetyStop || r.MaxMove > 0 {
		b.WriteString("--max-move N counts pictures; a copy whose picture is already gone is moved in addition to them\n")
	}
	switch {
	case r.NoExpire != "":
		fmt.Fprintf(&b, "expire did not run: %s\n", r.NoExpire)
	case r.Apply:
		b.WriteString("expire ran\n")
	default:
		b.WriteString("expire would run\n")
	}
	for _, n := range r.Notes {
		b.WriteString(n + "\n")
	}
	return b.String()
}

// ImagePruner moves pictures that nothing references to trash/, brings back
// those referenced again, and deletes old trash (UP-05 to UP-07).
type ImagePruner struct {
	store PictureStore
	refs  PictureRefs
	now   func() time.Time
}

// NewImagePruner builds a pruner. A nil store (uploads are off) makes every
// run refuse.
func NewImagePruner(store PictureStore, refs PictureRefs, now func() time.Time) *ImagePruner {
	return &ImagePruner{store: store, refs: refs, now: now}
}

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrPruneRefused, fmt.Sprintf(format, args...))
}

// describeDB says what went wrong with the database without the driver's
// words, which can hold the connection's settings.
func describeDB(err error) string {
	var state interface{ SQLState() string }
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &state):
		return "the database answered SQLSTATE " + state.SQLState()
	}
	return "the database did not answer"
}

// pruneRun is one run.
type pruneRun struct {
	*ImagePruner
	opts       PruneOptions
	report     *PruneReport
	referenced *image.References
	now        time.Time // ours
	storeNow   time.Time // the store's "now", against which ages are measured
	live       []image.Stored
	trash      []image.Stored // keys as listed, with the trash/ prefix
	liveCopies []image.Stored
	trashCopy  []image.Stored  // with the trash/ prefix
	isLive     map[string]bool // listed outside trash/
	touched    map[string]bool // keys restored or moved, or tried
	// inPlace and inTrash are where each picture is now: as listed, and
	// changed by what this run has done. A failed step leaves the key in
	// both. Without Apply they say where it would be.
	inPlace, inTrash map[string]bool
	moved            map[string]bool // pictures this run put into trash/
}

// Prune runs once. A nil report means the run was refused and nothing was
// changed. A report can come with ErrPruneSafetyStop or ErrPruneIncomplete.
func (p *ImagePruner) Prune(ctx context.Context, opts PruneOptions) (*PruneReport, error) {
	if p.store == nil {
		return nil, refuse("image storage is not set up")
	}
	run := &pruneRun{ImagePruner: p, opts: opts, report: &PruneReport{Apply: opts.Apply, MaxMove: opts.MaxMove}, now: p.now().UTC(),
		isLive: map[string]bool{}, touched: map[string]bool{},
		inPlace: map[string]bool{}, inTrash: map[string]bool{}, moved: map[string]bool{}}
	if opts.MaxMove < 0 {
		return nil, refuse("--max-move is below zero")
	}
	if opts.LastBackup.After(run.now) {
		return nil, refuse("--last-backup is in the future")
	}
	release, ok, err := p.refs.Lock(ctx)
	if err != nil {
		return nil, refuse("cannot take the lock: %s", describeDB(err))
	}
	if !ok {
		return nil, refuse("%s", picturesBusy)
	}
	defer release()
	if err := run.look(ctx); err != nil {
		return nil, err
	}
	return run.report, run.act(ctx)
}

// look reads everything a run needs and refuses when it cannot be trusted.
// The clock marker is the only thing it writes, and only with Apply, after
// every other check.
func (r *pruneRun) look(ctx context.Context) error {
	refs, err := r.refs.Snapshot(ctx)
	if err != nil {
		return refuse("cannot read the picture references: %s", describeDB(err))
	}
	if refs.Empty() {
		return refuse("the database references no picture at all; an empty or wrong database cannot decide what to delete")
	}
	r.referenced = refs
	objects, err := r.store.List(ctx)
	if err != nil {
		return refuse("cannot list the bucket: %v", err)
	}
	// Ages decide what is moved and what is deleted for good, so a picture
	// listed with no time is no ground to act on: it would count as ancient.
	for _, o := range objects {
		if o.LastModified.IsZero() && o.Key != pruneClockKey {
			return refuse("the bucket lists an object without a modification time")
		}
	}
	r.storeNow = r.now
	if r.opts.Apply {
		if err := r.readStoreClock(ctx); err != nil {
			return err
		}
	}

	slices.SortFunc(objects, func(a, b image.Stored) int { return strings.Compare(a.Key, b.Key) })
	for _, o := range objects {
		original, inTrash := strings.CutPrefix(o.Key, trashPrefix)
		switch {
		case image.ValidKey(o.Key):
			r.live = append(r.live, o)
			r.isLive[o.Key], r.inPlace[o.Key] = true, true
		case inTrash && image.ValidKey(original):
			r.trash = append(r.trash, o)
			r.inTrash[original] = true
		case image.ValidCopyKey(o.Key):
			r.liveCopies = append(r.liveCopies, o)
			r.isLive[o.Key] = true
		case inTrash && image.ValidCopyKey(original):
			r.trashCopy = append(r.trashCopy, o)
		case o.Key != pruneClockKey:
			r.report.Unrecognised.add(o.Key)
		}
	}
	r.report.Live, r.report.Trash = len(r.live), len(r.trash)
	r.report.Copies.Live, r.report.Copies.Trash = len(r.liveCopies), len(r.trashCopy)
	return nil
}

func (r *pruneRun) readStoreClock(ctx context.Context) error {
	if err := r.store.Put(ctx, pruneClockKey, []byte("clock")); err != nil {
		return refuse("cannot write the clock marker to the bucket")
	}
	marker, ok, err := r.store.Head(ctx, pruneClockKey)
	if err != nil || !ok {
		return refuse("cannot read the clock marker back from the bucket")
	}
	if skew := marker.LastModified.Sub(r.now); skew > pruneMaxSkew || skew < -pruneMaxSkew {
		return refuse("the storage's clock and this machine's differ by more than 10 minutes")
	}
	r.storeNow = marker.LastModified
	return nil
}

// act restores, moves and deletes, in that order.
func (r *pruneRun) act(ctx context.Context) error {
	r.restore(ctx)
	stopped, err := r.move(ctx)
	if err == nil {
		err = r.expire(ctx, stopped)
	}
	switch {
	case err != nil:
		if r.report.NoExpire == "" && r.report.Expired.Count == 0 && r.report.Copies.Expired == 0 {
			r.report.NoExpire = "the run stopped"
		}
		r.report.Notes = append(r.report.Notes, "the run stopped: "+describeDB(err))
		return fmt.Errorf("%w: asking the database again: %s", ErrPruneIncomplete, describeDB(err))
	case stopped && r.opts.Apply && r.report.Failed.Count > 0:
		return errors.Join(ErrPruneSafetyStop, ErrPruneIncomplete)
	case stopped && r.opts.Apply:
		return ErrPruneSafetyStop
	case r.report.Failed.Count > 0:
		return fmt.Errorf("%w: %d failed", ErrPruneIncomplete, r.report.Failed.Count)
	}
	return nil
}

// restore brings every referenced picture in trash/ back, never over an
// object that is there, and then the copies of referenced pictures.
func (r *pruneRun) restore(ctx context.Context) {
	for _, o := range r.trash {
		key := strings.TrimPrefix(o.Key, trashPrefix)
		if !r.referenced.Has(key) {
			continue
		}
		r.touched[key] = true
		if !r.opts.Apply {
			if !r.isLive[key] {
				r.report.Restored.add(key)
				r.inPlace[key] = true
				delete(r.inTrash, key)
			}
			continue
		}
		r.restoreKey(ctx, key, o.Size)
	}
	for _, o := range r.trashCopy {
		key := strings.TrimPrefix(o.Key, trashPrefix)
		if !r.referenced.Has(image.OriginalKey(key)) {
			continue
		}
		r.touched[key] = true
		if !r.opts.Apply {
			if !r.isLive[key] {
				r.report.Copies.Restored++
			}
			continue
		}
		r.restoreKey(ctx, key, o.Size)
	}
}

// restoreKey copies trash/key, of the given size, back to key unless an
// object is there already. That one is left as it is. For a picture, a size
// other than the trash copy's is a failure: one of the two is damaged and the
// person must look. A copy of a cover can be made again, so its size is not
// compared.
func (r *pruneRun) restoreKey(ctx context.Context, key string, size int64) {
	isCopy := image.ValidCopyKey(key)
	there, ok, err := r.store.Head(ctx, key)
	if err != nil || (ok && there.Size != size && !isCopy) {
		r.fail(key, key)
		return
	}
	if ok {
		r.inPlace[key] = true
		return
	}
	data, err := r.store.Get(ctx, trashPrefix+key)
	if err != nil || !r.copyTo(ctx, key, data, size) || r.store.Delete(ctx, trashPrefix+key) != nil {
		r.fail(key, key)
		return
	}
	r.inPlace[key] = true
	delete(r.inTrash, key)
	if isCopy {
		r.report.Copies.Restored++
	} else {
		r.report.Restored.add(key)
	}
}

// fail reports the object as failed; its key then counts as both in place and
// in trash/.
func (r *pruneRun) fail(object, key string) {
	r.report.Failed.add(object)
	r.inPlace[key], r.inTrash[key] = true, true
}

// copyTo writes data, which must be the size the listing told, to key and
// checks that the store has all of it. Only then may the source be deleted.
func (r *pruneRun) copyTo(ctx context.Context, key string, data []byte, size int64) bool {
	if int64(len(data)) != size || r.store.Put(ctx, key, data) != nil {
		return false
	}
	written, ok, err := r.store.Head(ctx, key)
	return err == nil && ok && written.Size == size
}

// move puts old unreferenced pictures into trash/, and then the copies whose
// picture is not in place. stopped is the 20% stop, which holds both; an
// error is a question the database did not answer, which ends the run.
func (r *pruneRun) move(ctx context.Context) (stopped bool, err error) {
	var unreferenced []image.Stored
	for _, o := range r.live {
		switch {
		case r.referenced.Has(o.Key):
		case r.storeNow.Sub(o.LastModified) < pruneMinAge:
			r.report.SkippedRecent.add(o.Key)
		default:
			unreferenced = append(unreferenced, o)
		}
	}
	r.report.OverFifth = len(unreferenced)*5 > len(r.live)
	if r.opts.MaxMove == 0 && r.report.OverFifth {
		r.report.SafetyStop = true
		if r.opts.Apply {
			return true, nil
		}
		stopped = true
	}
	if r.opts.MaxMove > 0 && len(unreferenced) > r.opts.MaxMove {
		slices.SortStableFunc(unreferenced, func(a, b image.Stored) int { return a.LastModified.Compare(b.LastModified) })
		unreferenced = unreferenced[:r.opts.MaxMove]
	}
	for _, o := range unreferenced {
		if !r.opts.Apply {
			r.movedPicture(o.Key)
			r.report.Moved.add(o.Key)
			continue
		}
		taken, err := r.refs.IsReferenced(ctx, o.Key)
		if err != nil {
			return false, err
		}
		if taken {
			continue
		}
		r.touched[o.Key] = true
		// A trash copy of another size may be the only whole one.
		old, ok, err := r.store.Head(ctx, trashPrefix+o.Key)
		if err != nil || (ok && old.Size != o.Size) {
			r.fail(o.Key, o.Key)
			continue
		}
		data, err := r.store.Get(ctx, o.Key)
		if errors.Is(err, image.ErrNoObject) {
			continue // gone since the listing: nothing to move
		}
		if err != nil || !r.copyTo(ctx, trashPrefix+o.Key, data, o.Size) || r.store.Delete(ctx, o.Key) != nil {
			r.fail(o.Key, o.Key)
			continue
		}
		r.movedPicture(o.Key)
		// A row may have taken the picture between the question and the
		// delete; then it comes straight back.
		taken, err = r.refs.IsReferenced(ctx, o.Key)
		if err != nil {
			r.report.Moved.add(o.Key)
			return false, err
		}
		if taken {
			r.restoreKey(ctx, o.Key, o.Size)
			continue
		}
		r.report.Moved.add(o.Key)
	}
	return stopped, r.moveCopies(ctx)
}

func (r *pruneRun) movedPicture(key string) {
	delete(r.inPlace, key)
	r.inTrash[key], r.moved[key] = true, true
}

// moveCopies puts into trash/ the copies whose picture is not in place and
// not referenced: at once when this run moved the picture, else when the copy
// is as old as a picture has to be. An older copy in trash/ is written over.
func (r *pruneRun) moveCopies(ctx context.Context) error {
	for _, o := range r.liveCopies {
		original := image.OriginalKey(o.Key)
		if r.inPlace[original] || r.referenced.Has(original) ||
			(!r.moved[original] && r.storeNow.Sub(o.LastModified) < pruneMinAge) {
			continue
		}
		if r.opts.Apply {
			taken, err := r.refs.IsReferenced(ctx, original)
			if err != nil {
				return err
			}
			if taken {
				continue
			}
			r.touched[o.Key] = true
			data, err := r.store.Get(ctx, o.Key)
			if errors.Is(err, image.ErrNoObject) {
				continue // gone since the listing: nothing to move
			}
			if err != nil || !r.copyTo(ctx, trashPrefix+o.Key, data, o.Size) || r.store.Delete(ctx, o.Key) != nil {
				r.report.Failed.add(o.Key)
				continue
			}
		}
		r.report.Copies.Moved++
	}
	return nil
}

// expire deletes from trash/ what can no longer be needed: the only step
// that cannot be undone. Pictures go first, then the copies of pictures that
// are neither in place nor in trash/.
func (r *pruneRun) expire(ctx context.Context, stopped bool) error {
	switch {
	case r.opts.LastBackup.IsZero():
		r.report.NoExpire = "no --last-backup"
	case stopped:
		r.report.NoExpire = "the 20% stop"
	}
	if r.report.NoExpire != "" {
		return nil
	}
	for _, o := range r.trash {
		key := strings.TrimPrefix(o.Key, trashPrefix)
		if r.isLive[key] || r.touched[key] {
			continue
		}
		deleted, err := r.deleteTrash(ctx, o.Key, key, key)
		if err != nil {
			return err
		}
		if deleted {
			delete(r.inTrash, key)
			r.report.Expired.add(key)
		}
	}
	for _, o := range r.trashCopy {
		key := strings.TrimPrefix(o.Key, trashPrefix)
		original := image.OriginalKey(key)
		if r.inPlace[original] || r.inTrash[original] || r.isLive[key] || r.touched[key] {
			continue
		}
		deleted, err := r.deleteTrash(ctx, o.Key, key, original)
		if err != nil {
			return err
		}
		if deleted {
			r.report.Copies.Expired++
		}
	}
	return nil
}

// deleteTrash deletes the trash object of key when it has been there long
// enough and the picture it belongs to is still unreferenced. deleted is also
// true when, without Apply, it would be. An error is a question the database
// did not answer.
func (r *pruneRun) deleteTrash(ctx context.Context, object, key, picture string) (deleted bool, err error) {
	// Asked again: the listing's time may be of an older copy.
	fresh, ok, err := r.store.Head(ctx, object)
	// Without a time the object would look as old as can be.
	if err != nil || (ok && fresh.LastModified.IsZero()) {
		r.fail(object, key)
		return false, nil
	}
	if !ok || r.storeNow.Sub(fresh.LastModified) < pruneTrashFor || !fresh.LastModified.Add(pruneBackupAfter).Before(r.opts.LastBackup) {
		return false, nil
	}
	if r.opts.Apply {
		taken, err := r.refs.IsReferenced(ctx, picture)
		if err != nil {
			return false, err
		}
		if taken {
			return false, nil
		}
		if r.store.Delete(ctx, object) != nil {
			r.fail(object, key)
			return false, nil
		}
	}
	return true, nil
}
