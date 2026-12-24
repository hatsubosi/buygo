package postgres

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// A domestic number is written while holding the order row only (layer 4):
// it must not need the group buy row. The 90-day clearing and the deletion
// of an account take the group buy row FOR UPDATE and then that group
// buy's orders, so if the write also wanted the group buy row (a foreign key
// from the number to the group buy does that), the two would wait for each
// other and PostgreSQL would abort one with a deadlock (A-19).
func TestWriteTrackingNumber_DomesticWriteDoesNotLockTheGroupBuy(t *testing.T) {
	db := pgtest.New(t)
	pgtest.FailOnDeadlock(t, db)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	gbID, o1 := testid.ID("gb1"), testid.ID("o1")
	orderrow.InsertAt(t, db, o1, gbID, testid.ID("u1"), orderrow.DefaultTime)

	inCallback, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	defer letGo()
	writeErr := make(chan error, 1)
	go func() {
		_, err := repo.WriteTrackingNumber(ctx, groupbuy.TrackingTarget{OrderID: o1}, "",
			func(gb *groupbuy.GroupBuy, _ []*groupbuy.TrackingNumber, _ *groupbuy.TrackingNumber) (*groupbuy.TrackingWrite, error) {
				close(inCallback) // the order row is locked now
				<-release
				now := time.Now()
				return &groupbuy.TrackingWrite{Insert: &groupbuy.TrackingNumber{ID: testid.ID("tn1"), GroupBuyID: gb.ID,
					OrderID: o1, Number: "X", CreatedBy: testid.ID("u1"), CreatedAt: now, UpdatedAt: now}}, nil
			})
		writeErr <- err
	}()
	select {
	case <-inCallback:
	case <-time.After(10 * time.Second):
		t.Fatal("the write never reached its callback")
	}

	// The clearing's sequence: the group buy FOR UPDATE, then its orders.
	clearing := db.Begin()
	require.NoError(t, clearing.Error)
	defer clearing.Rollback()
	// A wait that never ends is a failure, not a hung test.
	require.NoError(t, clearing.Exec(`SET LOCAL lock_timeout = '8s'`).Error)
	require.NoError(t, clearing.Exec(`SELECT id FROM group_buys WHERE id = ? FOR UPDATE`, gbID).Error)
	clearErr := make(chan error, 1)
	go func() {
		clearErr <- clearing.Exec(`SELECT id FROM orders WHERE group_buy_id = ? ORDER BY id FOR UPDATE`, gbID).Error
	}()
	require.Eventually(t, func() bool {
		var n int
		return db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%FROM orders WHERE group_buy_id%'`).Scan(&n).Error == nil && n == 1
	}, 5*time.Second, 10*time.Millisecond, "the clearing waits for the order row the write holds")

	letGo()
	for range 2 {
		select {
		case err := <-writeErr:
			assert.NoError(t, err, "the tracking write")
		case err := <-clearErr:
			assert.NoError(t, err, "the clearing's order lock")
			require.NoError(t, clearing.Commit().Error)
		case <-time.After(15 * time.Second):
			t.Fatal("neither finished: they are waiting for each other")
		}
	}
	var n int
	require.NoError(t, db.Raw(`SELECT count(*) FROM tracking_numbers WHERE order_id = ?`, o1).Scan(&n).Error)
	assert.Equal(t, 1, n)
}
