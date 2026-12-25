package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// favorites puts one new user per name on ownerID's 常用 VIP list and returns
// their IDs.
func (e *gbEnv) favorites(t *testing.T, ownerID string, names ...string) []string {
	t.Helper()
	ids := make([]string, len(names))
	for i, name := range names {
		ids[i] = fixtures.User(t, e.db, name, user.RoleUser).ID
		fixtures.FavoriteVip(t, e.db, ownerID, ids[i])
	}
	return ids
}

// vipIDs is the group buy's VIP list as its organizer reads it.
func (e *gbEnv) vipIDs(t *testing.T, groupBuyID string) []string {
	t.Helper()
	users, total, err := e.svc.ListGroupBuyVips(e.orgCtx, groupBuyID, 0, 0)
	require.NoError(t, err)
	require.Len(t, users, total)
	ids := []string{}
	for _, u := range users {
		ids = append(ids, u.ID)
	}
	return ids
}

func TestRule_VP12_NewGroupBuyTakesFavoriteVips(t *testing.T) {
	e := newGBEnv(t)
	favs := e.favorites(t, e.org.ID, "fav-a", "fav-b", "fav-c")

	id := e.create(t, nil)
	assert.ElementsMatch(t, favs, e.vipIDs(t, id))
}

func TestRule_VP12_NoFavoriteVipsAddsNobody(t *testing.T) {
	e := newGBEnv(t)

	id := e.create(t, nil)
	assert.Empty(t, e.vipIDs(t, id))
}

func TestRule_VP12_ListsAreIndependentAfterCreation(t *testing.T) {
	e := newGBEnv(t)
	favs := e.favorites(t, e.org.ID, "fav-a", "fav-b")
	id := e.create(t, nil)

	require.NoError(t, e.db.Exec(`DELETE FROM favorite_vips WHERE owner_id = ? AND user_id = ?`, e.org.ID, favs[0]).Error)
	assert.ElementsMatch(t, favs, e.vipIDs(t, id), "removing a favourite leaves the group buy")

	require.NoError(t, e.svc.RemoveGroupBuyVip(e.orgCtx, id, favs[1]))
	var kept []string
	require.NoError(t, e.db.Raw(`SELECT user_id FROM favorite_vips WHERE owner_id = ?`, e.org.ID).Scan(&kept).Error)
	assert.Equal(t, favs[1:], kept, "removing a VIP leaves the favourite list")

	later := e.favorites(t, e.org.ID, "fav-later")
	assert.Equal(t, favs[:1], e.vipIDs(t, id), "a later favourite joins no earlier group buy")
	assert.ElementsMatch(t, []string{favs[1], later[0]}, e.vipIDs(t, e.create(t, nil)))
}

func TestRule_VP12_SuspendedFavoriteIsCopied(t *testing.T) {
	e := newGBEnv(t)
	favs := e.favorites(t, e.org.ID, "fav-suspended")
	require.NoError(t, e.db.Exec(`UPDATE users SET suspended_at = now() WHERE id = ?`, favs[0]).Error)

	id := e.create(t, nil)
	assert.Equal(t, favs, e.vipIDs(t, id))
}

func TestRule_VP12_OwnListOnlyAndNoVipRate(t *testing.T) {
	e := newGBEnv(t)
	other := fixtures.User(t, e.db, "other-organizer", user.RoleOrganizer)
	e.favorites(t, other.ID, "theirs")
	mine := fixtures.User(t, e.db, "mine", user.RoleUser)
	fixtures.FavoriteVip(t, e.db, e.org.ID, mine.ID)

	id := e.create(t, nil)
	assert.Equal(t, []string{mine.ID}, e.vipIDs(t, id))
	assert.Nil(t, e.snapshot(t, id).VIPExchangeRate)

	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	v, err := e.svc.GetGroupBuy(fixtures.AuthContext(mine), id)
	require.NoError(t, err)
	assert.False(t, v.ViewerIsVIP)
}

func TestRule_VP12_CopyLeavesUpdatedAtAndSendsNothing(t *testing.T) {
	e := newGBEnv(t)
	e.favorites(t, e.org.ID, "fav-a")

	id := e.create(t, nil)
	require.Len(t, e.vipIDs(t, id), 1)
	var same bool
	require.NoError(t, e.db.Raw(`SELECT updated_at = created_at FROM group_buys WHERE id = ?`, id).Scan(&same).Error)
	assert.True(t, same)
	var notifications int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM notifications`).Scan(&notifications).Error)
	assert.Zero(t, notifications)
}

func TestRule_VP12_FavoriteOnTwoListsListedOnce(t *testing.T) {
	e := newGBEnv(t)
	other := fixtures.User(t, e.db, "other-organizer", user.RoleOrganizer)
	favs := e.favorites(t, e.org.ID, "shared")
	fixtures.FavoriteVip(t, e.db, other.ID, favs[0])

	id := e.create(t, nil)
	assert.Equal(t, favs, e.vipIDs(t, id))
}

// The copy does not count against VP-10's cap, so a favourite list has to fit
// in a group buy's.
func TestRule_VP12_FavoriteCapFitsVipCap(t *testing.T) {
	assert.LessOrEqual(t, user.MaxFavoriteVips, groupbuy.MaxVips)
}

func TestRule_VP12_SysAdminCopiesOwnList(t *testing.T) {
	e := newGBEnv(t)
	admin := fixtures.User(t, e.db, "admin", user.RoleSysAdmin)
	e.favorites(t, e.org.ID, "organizers")
	favs := e.favorites(t, admin.ID, "admins")

	v, err := e.svc.CreateGroupBuy(fixtures.AuthContext(admin), fullSettings())
	require.NoError(t, err)
	users, _, err := e.svc.ListGroupBuyVips(fixtures.AuthContext(admin), v.GroupBuy.ID, 0, 0)
	require.NoError(t, err)
	require.Len(t, users, 1)
	assert.Equal(t, favs[0], users[0].ID)
}
