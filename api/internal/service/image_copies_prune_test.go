package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/service"
)

// copyOf is the key of the JPEG copy stored next to a cover's WebP.
func copyOf(key string) string { return strings.TrimSuffix(key, ".webp") + ".jpg" }

// addPair stores a cover and its copy, of the given ages, and gives back the
// cover's key.
func (s *fakeStore) addPair(prefix string, pictureAge, copyAge time.Duration) string {
	k := newKey()
	s.add(prefix+k, pictureAge)
	s.add(prefix+copyOf(k), copyAge)
	return k
}

// later is a pruner that runs that long after pruneNow, on a store whose clock
// has moved along.
func later(store *fakeStore, refs *fakeRefs, by time.Duration) *service.ImagePruner {
	store.now = pruneNow.Add(by)
	return service.NewImagePruner(store, refs, func() time.Time { return pruneNow.Add(by) })
}

func backedUpAt(at time.Time) service.PruneOptions {
	return service.PruneOptions{Apply: true, LastBackup: at}
}

func TestRule_PV08_CopyFollowsItsPicture(t *testing.T) {
	t.Run("moved after its picture, however young the copy is", func(t *testing.T) {
		store, refs, p := pruneFixture()
		kept := refs.keys[0]
		store.add(copyOf(kept), 100*day)
		k := store.addPair("", 100*day, time.Hour)

		rep, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.Equal(t, []string{"put trash/" + k, "delete " + k, "put trash/" + copyOf(k), "delete " + copyOf(k)}, changes(store))
		assert.True(t, store.has(copyOf(kept)), "the copy of a referenced picture stays")
		assert.Equal(t, 1, rep.Moved.Count, "copies are not counted with the pictures")
		assert.Contains(t, rep.Text(), "preview copies: live 2, trash 0, restored 0, moved 1, expired 0")
		assert.Zero(t, rep.Unrecognised)
	})

	t.Run("restored after its picture", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := store.addPair("trash/", day, day)
		refs.keys = append(refs.keys, k)

		rep, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.Equal(t, []string{"put " + k, "delete trash/" + k, "put " + copyOf(k), "delete trash/" + copyOf(k)}, changes(store))
		assert.Contains(t, rep.Text(), "preview copies: live 0, trash 1, restored 1, moved 0, expired 0")
	})

	t.Run("deleted after its picture", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.addPair("trash/", 40*day, 40*day)

		rep, err := p.Prune(context.Background(), backedUp())
		require.NoError(t, err)
		assert.Equal(t, []string{"delete trash/" + k, "delete trash/" + copyOf(k)}, changes(store))
		assert.Contains(t, rep.Text(), "preview copies: live 0, trash 1, restored 0, moved 0, expired 1")
	})

	t.Run("a copy without a picture waits 48 hours", func(t *testing.T) {
		store, _, p := pruneFixture()
		young := store.add(copyOf(newKey()), 47*time.Hour)
		old := store.add(copyOf(newKey()), 48*time.Hour)

		_, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.True(t, store.has(young))
		assert.False(t, store.has(old))
		assert.True(t, store.has("trash/"+old))
	})

	t.Run("referenced when asked again, by its picture's key", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := newKey()
		store.add(copyOf(k), 100*day)
		refs.late[k] = true
		trashed := newKey()
		store.add("trash/"+copyOf(trashed), 100*day)
		refs.late[trashed] = true

		_, err := p.Prune(context.Background(), backedUp())
		require.NoError(t, err)
		assert.Empty(t, changes(store))
	})

	t.Run("its picture is taken back right after the move", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := store.addPair("", 100*day, 100*day)
		// Not referenced when asked before the move, referenced after it.
		refs.ask = func(_ string, n int) (bool, error) { return n == 2, nil }

		rep, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.Equal(t, []string{"put trash/" + k, "delete " + k, "put " + k, "delete trash/" + k}, changes(store))
		assert.True(t, store.has(k) && store.has(copyOf(k)))
		assert.Zero(t, rep.Moved.Count)
		assert.Equal(t, 1, rep.Restored.Count)
		assert.Contains(t, rep.Text(), "preview copies: live 1, trash 0, restored 0, moved 0, expired 0")
	})

	t.Run("a report changes nothing and counts what would be done", func(t *testing.T) {
		store, refs, p := pruneFixture()
		store.addPair("", 100*day, 100*day)
		back := store.addPair("trash/", day, day)
		refs.keys = append(refs.keys, back)
		store.addPair("trash/", 40*day, 40*day)

		rep, err := p.Prune(context.Background(), service.PruneOptions{LastBackup: pruneNow})
		require.NoError(t, err)
		assert.Empty(t, store.writes)
		assert.Contains(t, rep.Text(), "preview copies: live 1, trash 2, restored 1, moved 1, expired 1")
	})

	t.Run("a failed question about a copy stops the run", func(t *testing.T) {
		store, refs, p := pruneFixture()
		a, b := store.add(copyOf(newKey()), 100*day), store.add("trash/"+copyOf(newKey()), 100*day)
		refs.askErr = errors.New("boom")

		rep, err := p.Prune(context.Background(), backedUp())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.Empty(t, changes(store))
		assert.True(t, store.has(a) && store.has(b))
		assert.Contains(t, rep.Text(), "expire did not run")
	})
}

func TestRule_PV08_MaxMoveDoesNotSplitThePair(t *testing.T) {
	store, _, p := pruneFixture()
	first := store.addPair("", 90*day, 3*day)
	// The second picture's copy is the oldest object of all.
	second := store.addPair("", 60*day, 99*day)

	rep, err := p.Prune(context.Background(), service.PruneOptions{Apply: true, MaxMove: 1})
	require.NoError(t, err)
	assert.False(t, store.has(first) || store.has(copyOf(first)))
	assert.True(t, store.has(second) && store.has(copyOf(second)))
	assert.Equal(t, 1, rep.Moved.Count)
	assert.Contains(t, rep.Text(), "moved 1, expired 0")
}

func TestRule_PV08_CopyOutlivesThePictureInTrash(t *testing.T) {
	t.Run("the picture is in trash/", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.addPair("trash/", 20*day, 40*day)

		_, err := p.Prune(context.Background(), backedUp())
		require.NoError(t, err)
		assert.True(t, store.has("trash/"+copyOf(k)))
	})

	// What a run leaves that restored the picture and failed to restore its
	// copy, when the reference is gone again soon after.
	t.Run("the picture is in place, too new to move", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.add(newKey(), time.Hour)
		old := store.add("trash/"+copyOf(k), 40*day)

		_, err := p.Prune(context.Background(), backedUp())
		require.NoError(t, err)
		assert.True(t, store.has(k))
		assert.True(t, store.has(old))
	})

	t.Run("the picture could not be deleted from trash/", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.addPair("trash/", 40*day, 40*day)
		store.delErr["trash/"+k] = errors.New("boom")

		_, err := p.Prune(context.Background(), backedUp())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.True(t, store.has("trash/"+copyOf(k)))
	})

	// The picture comes back without its copy, and is moved again long after.
	t.Run("moved again in the run that expires", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := store.addPair("", 100*day, 100*day)
		_, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		require.True(t, store.has("trash/"+k) && store.has("trash/"+copyOf(k)))

		refs.keys = append(refs.keys, k)
		store.putErr[copyOf(k)] = errors.New("boom")
		_, err = later(store, refs, 10*day).Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		require.True(t, store.has(k))
		require.False(t, store.has(copyOf(k)))
		delete(store.putErr, copyOf(k))

		refs.keys = refs.keys[:4]
		at := pruneNow.Add(40 * day)
		_, err = later(store, refs, 40*day).Prune(context.Background(), backedUpAt(at))
		require.NoError(t, err)
		require.True(t, store.has("trash/"+k), "moved in this run")
		assert.True(t, store.has("trash/"+copyOf(k)), "its copy is 40 days in the trash and stays")

		refs.keys = append(refs.keys, k)
		_, err = later(store, refs, 40*day).Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.True(t, store.has(k) && store.has(copyOf(k)))
	})
}

func TestRule_PV08_FailedMoveKeepsTheCopy(t *testing.T) {
	breaks := map[string]func(*fakeStore, string){
		"the trash copy cannot be written": func(s *fakeStore, k string) { s.putErr["trash/"+k] = errors.New("boom") },
		"the picture cannot be deleted":    func(s *fakeStore, k string) { s.delErr[k] = errors.New("boom") },
	}
	for name, set := range breaks {
		t.Run(name, func(t *testing.T) {
			store, _, p := pruneFixture()
			k := store.addPair("", 100*day, 100*day)
			old := store.add("trash/"+copyOf(k), 100*day)
			set(store, k)

			rep, err := p.Prune(context.Background(), backedUp())
			require.ErrorIs(t, err, service.ErrPruneIncomplete)
			assert.True(t, store.has(copyOf(k)) && store.has(old))
			assert.Equal(t, []string{k}, rep.Failed.Keys)
		})
	}

	t.Run("a picture taken back right after the move that could not be restored", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := store.addPair("", 100*day, 100*day)
		refs.ask = func(_ string, n int) (bool, error) { return n == 2, nil }
		store.putErr[k] = errors.New("boom")

		_, err := p.Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.True(t, store.has(copyOf(k)))
	})

	t.Run("a copy that cannot be moved is reported and stays", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.addPair("", 100*day, 100*day)
		store.putErr["trash/"+copyOf(k)] = errors.New("boom")

		rep, err := p.Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.True(t, store.has(copyOf(k)))
		assert.True(t, store.has("trash/"+k))
		assert.Equal(t, []string{copyOf(k)}, rep.Failed.Keys)
	})
}

// A --max-move run must not take a copy and leave its picture: the copy would
// be deleted 30 days on, and the picture, still there, could be attached.
func TestRule_PV08_ReattachedPictureKeepsItsCopy(t *testing.T) {
	store, refs, p := pruneFixture()
	first := store.addPair("", 90*day, 3*day)
	second := store.addPair("", 80*day, 3*day)
	// k's copy is the oldest object of all.
	k := store.addPair("", 60*day, 99*day)
	_, err := p.Prune(context.Background(), service.PruneOptions{Apply: true, MaxMove: 1})
	require.NoError(t, err)
	require.False(t, store.has(first))
	require.True(t, store.has(second) && store.has(k) && store.has(copyOf(k)))

	at := pruneNow.Add(40 * day)
	_, err = later(store, refs, 40*day).Prune(context.Background(), service.PruneOptions{Apply: true, MaxMove: 1, LastBackup: at})
	require.NoError(t, err)
	require.False(t, store.has("trash/"+first), "deleted for good")
	require.False(t, store.has(second), "moved by this run")
	require.True(t, store.has(k), "still attachable")

	refs.keys = append(refs.keys, k)
	_, err = later(store, refs, 40*day).Prune(context.Background(), backedUpAt(at))
	require.NoError(t, err)
	assert.True(t, store.has(k))
	assert.True(t, store.has(copyOf(k)))
}

func TestRule_PV09_CopiesAreNotCountedInTheFifth(t *testing.T) {
	t.Run("copies of kept pictures do not make the share look small", func(t *testing.T) {
		store, refs, p := pruneFixture()
		for _, k := range refs.keys {
			store.add(copyOf(k), 100*day)
		}
		a, b := store.add(newKey(), 100*day), store.add(newKey(), 100*day)
		lone := store.add(copyOf(newKey()), 100*day)

		rep, err := p.Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneSafetyStop)
		assert.True(t, store.has(a) && store.has(b))
		assert.True(t, store.has(lone), "the stop holds the copies too")
		assert.Empty(t, changes(store))
		assert.Equal(t, 6, rep.Live)
	})

	t.Run("copies without a picture do not trip the stop", func(t *testing.T) {
		store, _, p := pruneFixture()
		for range 5 {
			store.add(copyOf(newKey()), 100*day)
		}
		store.add("trash/"+copyOf(newKey()), day)

		rep, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.Equal(t, 4, rep.Live)
		assert.Zero(t, rep.Trash)
		assert.Zero(t, rep.Moved.Count)
		assert.Contains(t, rep.Text(), "preview copies: live 5, trash 1, restored 0, moved 5, expired 0")
	})
}

func TestRule_PV09_CopyOfAnotherSizeIsNoFailure(t *testing.T) {
	t.Run("restoring leaves the copy in place", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := newKey()
		store.add(k, time.Hour)
		store.add("trash/"+copyOf(k), 100*day)
		store.objects[copyOf(k)] = fakeObject{data: []byte("new"), modified: pruneNow}
		refs.keys = append(refs.keys, k)

		_, err := p.Prune(context.Background(), backedUp())
		require.NoError(t, err)
		assert.Empty(t, changes(store))
		assert.Equal(t, []byte("new"), store.objects[copyOf(k)].data)
	})

	t.Run("moving writes over the older copy in trash/", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.addPair("", 100*day, 100*day)
		store.objects["trash/"+copyOf(k)] = fakeObject{data: []byte("old"), modified: pruneNow.Add(-100 * day)}
		want := store.objects[copyOf(k)].data

		_, err := p.Prune(context.Background(), backedUp())
		require.NoError(t, err)
		assert.False(t, store.has(copyOf(k)))
		assert.Equal(t, want, store.objects["trash/"+copyOf(k)].data)
	})
}
