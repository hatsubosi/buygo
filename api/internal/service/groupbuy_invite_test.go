package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

const inviteDay = 24 * time.Hour

// invEnv adds the user service (which accepts invites) and a plain user to
// the lifecycle people.
type invEnv struct {
	*lcEnv
	users *service.UserService
	plain *user.User
}

func newInvEnv(t *testing.T) *invEnv {
	t.Helper()
	e := &invEnv{lcEnv: newLCEnv(t)}
	sessions := service.NewSessionService(postgres.NewUserRepository(e.db), postgres.NewSessionRepository(e.db), postgres.NewAccessTokenRepository(e.db), e.clk.Now)
	e.users = service.NewUserService(postgres.NewUserRepository(e.db), postgres.NewIdentityRepository(e.db), postgres.NewAccessTokenRepository(e.db),
		postgres.NewManagementRepository(e.db), postgres.NewUserAdminRepository(e.db), sessions, e.clk.Now)
	e.plain = fixtures.User(t, e.db, "plain-1", user.RoleUser)
	return e
}

// invite creates an invite as the creator and returns its ID and token.
func (e *invEnv) invite(t *testing.T, gbID string) (string, string) {
	t.Helper()
	inv, token, err := e.svc.CreateManagerInvite(e.orgCtx, gbID, nil)
	require.NoError(t, err)
	return inv.ID, token
}

func (e *invEnv) accept(u *user.User, token string) (*user.ManagerInviteTarget, error) {
	return e.users.AcceptManagerInvite(fixtures.AuthContext(u), token)
}

type inviteRow struct {
	RevokedAt *time.Time
	UsedAt    *time.Time
	UsedBy    *string
}

func (e *invEnv) row(t *testing.T, id string) inviteRow {
	t.Helper()
	var r inviteRow
	require.NoError(t, e.db.Raw(`SELECT revoked_at, used_at, used_by FROM manager_invites WHERE id = ?`, id).Scan(&r).Error)
	return r
}

func (e *invEnv) managerRows(t *testing.T, gbID, userID string) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM group_buy_managers WHERE group_buy_id = ? AND user_id = ?`, gbID, userID).Scan(&n).Error)
	return n
}

func (e *invEnv) managerIDs(t *testing.T, gbID string) []string {
	t.Helper()
	return e.snapshot(t, gbID).ManagerIDs
}

func reasonOf(err error) string {
	r, _ := domainerr.ReasonOf(err)
	return r
}

func TestRule_GB07_InviteLinkMakesManager(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)

	inv, token, err := e.svc.CreateManagerInvite(e.orgCtx, id, nil)
	require.NoError(t, err)
	assert.NotEmpty(t, token)
	assert.True(t, inv.ExpiresAt.Equal(gbStart.Add(7*inviteDay)), "default is 7 days: %v", inv.ExpiresAt)
	assert.True(t, inv.CreatedAt.Equal(gbStart))

	// Only the hash is stored.
	var stored struct{ TokenHash []byte }
	require.NoError(t, e.db.Raw(`SELECT token_hash FROM manager_invites WHERE id = ?`, inv.ID).Scan(&stored).Error)
	assert.Equal(t, auth.HashSecret(token), stored.TokenHash)
	assert.NotEqual(t, []byte(token), stored.TokenHash)

	// Anyone logged in may accept; the role does not matter.
	before := e.snapshot(t, id).UpdatedAt
	target, err := e.accept(e.plain, token)
	require.NoError(t, err)
	assert.Equal(t, id, target.GroupBuyID)
	assert.Empty(t, target.EventID)
	v, err := e.svc.GetGroupBuy(fixtures.AuthContext(e.plain), id)
	require.NoError(t, err)
	assert.True(t, v.CanManage, "the draft is visible and manageable now")
	assert.Equal(t, []string{e.plain.ID}, e.managerIDs(t, id))
	r := e.row(t, inv.ID)
	require.NotNil(t, r.UsedAt)
	assert.True(t, r.UsedAt.Equal(gbStart))
	assert.Equal(t, e.plain.ID, *r.UsedBy)
	assert.True(t, e.snapshot(t, id).UpdatedAt.Equal(before), "invites do not touch updated_at")

	// It works once.
	second := fixtures.User(t, e.db, "plain-2", user.RoleUser)
	_, err = e.accept(second, token)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	assert.Equal(t, []string{e.plain.ID}, e.managerIDs(t, id))

	t.Run("expires_at bounds", func(t *testing.T) {
		at := func(d time.Duration) *time.Time { x := gbStart.Add(d); return &x }
		for name, d := range map[string]time.Duration{"now": 0, "past": -time.Hour, "over 30 days": 30*inviteDay + time.Second, "31 days": 31 * inviteDay} {
			_, _, err := e.svc.CreateManagerInvite(e.orgCtx, id, at(d))
			require.ErrorIs(t, err, service.ErrInvalidArgument, name)
		}
		inv, _, err := e.svc.CreateManagerInvite(e.orgCtx, id, at(30*inviteDay))
		require.NoError(t, err)
		assert.True(t, inv.ExpiresAt.Equal(gbStart.Add(30*inviteDay)))
		inv, _, err = e.svc.CreateManagerInvite(e.orgCtx, id, at(time.Second))
		require.NoError(t, err)
		assert.True(t, inv.ExpiresAt.Equal(gbStart.Add(time.Second)))
	})

	t.Run("who may create one, in any status", func(t *testing.T) {
		_, _, err := e.svc.CreateManagerInvite(context.Background(), id, nil)
		require.ErrorIs(t, err, service.ErrUnauthorized)
		_, _, err = e.svc.CreateManagerInvite(e.strangerCtx, id, nil)
		require.ErrorIs(t, err, service.ErrNotFound, "a draft is hidden from strangers")
		_, _, err = e.svc.CreateManagerInvite(e.orgCtx, fixtures.ID("nope"), nil)
		require.ErrorIs(t, err, service.ErrNotFound)
		for _, s := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusArchived, groupbuy.GroupBuyStatusDraft} {
			e.setStatus(t, id, s)
			_, _, err = e.svc.CreateManagerInvite(e.orgCtx, id, nil)
			require.NoError(t, err, "creator, status %v", s)
			_, _, err = e.svc.CreateManagerInvite(e.adminCtx, id, nil)
			require.NoError(t, err, "sysadmin, status %v", s)
			_, _, err = e.svc.CreateManagerInvite(fixtures.AuthContext(e.plain), id, nil)
			require.ErrorIs(t, err, service.ErrPermissionDenied, "a manager, status %v", s)
		}
		e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
		_, _, err = e.svc.CreateManagerInvite(e.strangerCtx, id, nil)
		require.ErrorIs(t, err, service.ErrPermissionDenied, "visible to all, managed by none")
	})
}

func TestRule_GB08_ExpiredRevokedOrUsedInviteRejected(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	u := func(name string) *user.User { return fixtures.User(t, e.db, name, user.RoleUser) }

	t.Run("expired", func(t *testing.T) {
		at := gbStart.Add(time.Hour)
		_, token, err := e.svc.CreateManagerInvite(e.orgCtx, id, &at)
		require.NoError(t, err)
		e.clk.Advance(time.Hour) // expires_at <= now
		_, err = e.accept(u("late"), token)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
		e.clk.Set(gbStart)
	})
	t.Run("revoked", func(t *testing.T) {
		inviteID, token := e.invite(t, id)
		require.NoError(t, e.svc.RevokeManagerInvite(e.orgCtx, inviteID))
		_, err := e.accept(u("revoked-1"), token)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	})
	t.Run("used", func(t *testing.T) {
		_, token := e.invite(t, id)
		_, err := e.accept(u("first"), token)
		require.NoError(t, err)
		_, err = e.accept(u("second"), token)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	})
	t.Run("a creator or manager opening it does not use it up", func(t *testing.T) {
		inviteID, token := e.invite(t, id)
		for _, who := range []*user.User{e.org, e.plain} {
			if who == e.plain {
				fixtures.GroupBuyManager(t, e.db, id, who.ID)
			}
			target, err := e.accept(who, token)
			require.NoError(t, err)
			assert.Equal(t, id, target.GroupBuyID)
			assert.Nil(t, e.row(t, inviteID).UsedAt)
		}
		managers := e.managerIDs(t, id)
		assert.NotContains(t, managers, e.org.ID)
		// Still good for somebody else.
		fresh := u("fresh")
		_, err := e.accept(fresh, token)
		require.NoError(t, err)
		assert.NotNil(t, e.row(t, inviteID).UsedAt)
	})
	t.Run("unknown token", func(t *testing.T) {
		_, err := e.accept(u("lost"), "no-such-token")
		require.ErrorIs(t, err, service.ErrNotFound)
		_, err = e.users.AcceptManagerInvite(context.Background(), "x")
		require.ErrorIs(t, err, service.ErrUnauthorized)
	})
}

func TestRule_AZ01_ForeignIdsRejected(t *testing.T) {
	e := newInvEnv(t)
	a := e.create(t, nil)
	other := fixtures.User(t, e.db, "creator-b", user.RoleOrganizer)
	bv, err := e.svc.CreateGroupBuy(fixtures.AuthContext(other), withSettings(nil))
	require.NoError(t, err)
	b := bv.GroupBuy.ID
	inviteB, _, err := e.svc.CreateManagerInvite(fixtures.AuthContext(other), b, nil)
	require.NoError(t, err)

	// The creator of A cannot revoke B's invite, and cannot tell it exists.
	err = e.svc.RevokeManagerInvite(e.orgCtx, inviteB.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Nil(t, e.row(t, inviteB.ID).RevokedAt)
	// Same once B is open and visible to everybody: still not theirs.
	e.setStatus(t, b, groupbuy.GroupBuyStatusActive)
	err = e.svc.RevokeManagerInvite(e.orgCtx, inviteB.ID)
	require.ErrorIs(t, err, service.ErrNotFound, "B is public, its invites are not")
	assert.Nil(t, e.row(t, inviteB.ID).RevokedAt)

	// An event invite is not a group buy invite.
	ev := fixtures.Event(t, e.db, "event", e.org.ID)
	evInvite := fixtures.ID("event-invite")
	require.NoError(t, e.db.Exec(`INSERT INTO manager_invites (id, token_hash, event_id, created_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, evInvite, auth.HashSecret("ev"), ev, e.org.ID, gbStart.Add(inviteDay), gbStart).Error)
	require.ErrorIs(t, e.svc.RevokeManagerInvite(e.orgCtx, evInvite), service.ErrNotFound)
	require.ErrorIs(t, e.svc.RevokeManagerInvite(e.adminCtx, evInvite), service.ErrNotFound)
	assert.Nil(t, e.row(t, evInvite).RevokedAt)
	require.ErrorIs(t, e.svc.RevokeManagerInvite(e.orgCtx, fixtures.ID("no-invite")), service.ErrNotFound)

	// A's own invite is revoked as usual.
	inviteA, _ := e.invite(t, a)
	require.NoError(t, e.svc.RevokeManagerInvite(e.orgCtx, inviteA))
	assert.NotNil(t, e.row(t, inviteA).RevokedAt)

	// Nor can they reach a product a member proposed in B (PX-20, PX-21), or
	// tell it is there, through B's IDs or through an order of their own A.
	pb, err := e.svc.AddProduct(fixtures.AuthContext(other), b, matcha())
	require.NoError(t, err)
	require.NoError(t, e.db.Exec(`UPDATE products SET proposed_by = ? WHERE id = ?`, e.plain.ID, pb.ID).Error)
	_, err = e.svc.UpdateProduct(e.orgCtx, pb.ID, matcha(), nil)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.ErrorIs(t, e.svc.DeleteProduct(e.orgCtx, pb.ID), service.ErrNotFound)
	e.setStatus(t, a, groupbuy.GroupBuyStatusActive)
	_, _, err = e.svc.AdjustOrder(e.orgCtx, service.AdjustOrderInput{GroupBuyID: a, UserID: e.plain.ID, Contact: &lineContact,
		Items: []service.DesiredQuantity{want(pb.Specs[0], 1)}})
	require.ErrorIs(t, err, service.ErrNotFound)
	var left int
	require.NoError(t, e.db.Raw(`SELECT (SELECT count(*) FROM products WHERE id = ? AND name = ?) + (SELECT count(*) FROM orders)`,
		pb.ID, pb.Name).Scan(&left).Error)
	assert.Equal(t, 1, left, "B's product is unchanged and no order was made")

	// Nor B's proposals: by ID they are not there, and the list is refused.
	proposal := fixtures.ID("b-proposal")
	require.NoError(t, e.db.Exec(`INSERT INTO proposals (id, group_buy_id, user_id, name, price_original, source_currency, quantity, created_at, updated_at)
		VALUES (?, ?, ?, 'n', 1, 'JPY', 1, now(), now())`, proposal, b, e.plain.ID).Error)
	_, err = e.svc.UpdateMyProposal(e.orgCtx, proposal, service.ProposalInput{URL: "https://a.example", Name: "x", PriceOriginal: "1", Quantity: 1})
	require.ErrorIs(t, err, service.ErrNotFound)
	require.ErrorIs(t, e.svc.WithdrawMyProposal(e.orgCtx, proposal), service.ErrNotFound)
	_, err = e.svc.ListProposals(e.orgCtx, b, 0, 0, 0)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	mine, err := e.svc.ListMyProposals(e.orgCtx, b, 0, 0)
	require.NoError(t, err)
	assert.Empty(t, mine.Proposals, "only one's own")
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM proposals WHERE id = ? AND name = 'n' AND version = 1`, proposal).Scan(&left).Error)
	assert.Equal(t, 1, left, "B's proposal is unchanged")

	// Nor reviewing B's proposals, or listing B's proposed products.
	_, _, err = e.svc.AcceptProposal(e.orgCtx, service.AcceptProposalInput{ProposalID: proposal, ExpectedVersion: 1, Name: "x", PriceOriginal: "1", Quantity: 1})
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.svc.RejectProposal(e.orgCtx, proposal, 1, "")
	require.ErrorIs(t, err, service.ErrNotFound)
	theirs := fixtures.ID("b-proposed-product")
	require.NoError(t, e.db.Exec(`INSERT INTO products (id, group_buy_id, name, price_original, price_final, sort_order, proposed_by, created_at)
		VALUES (?, ?, 'p', 1, 1, 0, ?, now())`, theirs, b, e.plain.ID).Error)
	_, err = e.svc.ConvertProposedProduct(e.orgCtx, theirs)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.NoError(t, e.db.Raw(`SELECT (SELECT count(*) FROM products WHERE id = ? AND proposed_by IS NOT NULL)
		+ (SELECT count(*) FROM proposals WHERE id = ? AND status = 'pending')`, theirs, proposal).Scan(&left).Error)
	assert.Equal(t, 2, left, "both as they were")
}

func TestRevokeManagerInvite_Rules(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	fixtures.GroupBuyManager(t, e.db, id, e.manager.ID)
	inviteID, _ := e.invite(t, id)

	require.ErrorIs(t, e.svc.RevokeManagerInvite(context.Background(), inviteID), service.ErrUnauthorized)
	require.ErrorIs(t, e.svc.RevokeManagerInvite(e.strangerCtx, inviteID), service.ErrNotFound, "draft hidden")
	require.ErrorIs(t, e.svc.RevokeManagerInvite(e.mgrCtx, inviteID), service.ErrPermissionDenied)
	assert.Nil(t, e.row(t, inviteID).RevokedAt)

	e.clk.Advance(time.Hour)
	require.NoError(t, e.svc.RevokeManagerInvite(e.adminCtx, inviteID), "a sysadmin counts as creator")
	revoked := e.row(t, inviteID).RevokedAt
	require.NotNil(t, revoked)
	assert.True(t, revoked.Equal(gbStart.Add(time.Hour)))
	e.clk.Advance(time.Hour)
	require.NoError(t, e.svc.RevokeManagerInvite(e.orgCtx, inviteID), "revoking again succeeds")
	assert.True(t, e.row(t, inviteID).RevokedAt.Equal(*revoked), "and changes nothing")

	// A used invite cannot be revoked; the manager has to be removed.
	usedID, usedToken := e.invite(t, id)
	_, err := e.accept(e.plain, usedToken)
	require.NoError(t, err)
	err = e.svc.RevokeManagerInvite(e.orgCtx, usedID)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Nil(t, e.row(t, usedID).RevokedAt)
}

func TestRule_TK05_TokenCannotAcceptManagerInvite(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	inviteID, token := e.invite(t, id)

	viaTok := auth.NewContext(context.Background(), auth.Identity{UserID: e.plain.ID, Role: e.plain.Role, ViaToken: true})
	_, err := e.users.AcceptManagerInvite(viaTok, token)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	assert.Nil(t, e.row(t, inviteID).UsedAt, "the invite is not used up")
	assert.Empty(t, e.managerIDs(t, id))

	_, err = e.accept(e.plain, token)
	require.NoError(t, err, "a session still works")
}

func TestRule_FM04_ManagerCanLeave(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	m1, m2 := e.manager, e.plain
	fixtures.GroupBuyManager(t, e.db, id, m1.ID)
	fixtures.GroupBuyManager(t, e.db, id, m2.ID)
	m1Ctx := fixtures.AuthContext(m1)
	require.NoError(t, e.db.Exec(`INSERT INTO favorite_managers (owner_id, user_id) VALUES (?, ?), (?, ?)`,
		e.org.ID, m1.ID, m1.ID, m2.ID).Error)
	favorites := func() int64 {
		var n int64
		require.NoError(t, e.db.Raw(`SELECT count(*) FROM favorite_managers`).Scan(&n).Error)
		return n
	}

	require.ErrorIs(t, e.svc.RemoveManager(context.Background(), id, m1.ID), service.ErrUnauthorized)
	require.ErrorIs(t, e.svc.RemoveManager(e.strangerCtx, id, m1.ID), service.ErrNotFound, "outsider, draft")
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	require.ErrorIs(t, e.svc.RemoveManager(e.strangerCtx, id, m1.ID), service.ErrPermissionDenied, "outsider, visible group buy (AZ-01)")
	require.ErrorIs(t, e.svc.RemoveManager(e.orgCtx, fixtures.ID("nope"), m1.ID), service.ErrNotFound)

	require.ErrorIs(t, e.svc.RemoveManager(m1Ctx, id, m2.ID), service.ErrPermissionDenied, "a manager removes only themself")
	require.ErrorIs(t, e.svc.RemoveManager(m1Ctx, id, e.org.ID), service.ErrPermissionDenied)
	assert.ElementsMatch(t, []string{m1.ID, m2.ID}, e.managerIDs(t, id))

	require.NoError(t, e.svc.RemoveManager(m1Ctx, id, m1.ID), "leaving")
	assert.Equal(t, []string{m2.ID}, e.managerIDs(t, id))
	require.ErrorIs(t, e.svc.RemoveManager(m1Ctx, id, m1.ID), service.ErrPermissionDenied, "no longer a manager: an outsider")

	// Creator and sysadmin remove any manager; the creator is not a manager.
	require.ErrorIs(t, e.svc.RemoveManager(e.orgCtx, id, e.stranger.ID), service.ErrNotFound, "target is not a manager")
	require.ErrorIs(t, e.svc.RemoveManager(e.orgCtx, id, e.org.ID), service.ErrNotFound, "target is the creator")
	require.ErrorIs(t, e.svc.RemoveManager(e.adminCtx, id, e.org.ID), service.ErrNotFound)
	require.NoError(t, e.svc.RemoveManager(e.adminCtx, id, m2.ID))
	fixtures.GroupBuyManager(t, e.db, id, m1.ID)
	require.NoError(t, e.svc.RemoveManager(e.orgCtx, id, m1.ID))
	assert.Empty(t, e.managerIDs(t, id))
	assert.EqualValues(t, 2, favorites(), "favourite lists are untouched")
}

// revokedAt is when the invite was revoked; nil while it is not.
func (e *invEnv) revokedAt(t *testing.T, id string) *time.Time {
	t.Helper()
	return e.row(t, id).RevokedAt
}

// Only a creator (or a sysadmin) makes invites, so the person who stops
// running a group buy with invites of their own is a former creator who was
// left on as a manager by a transfer (GB-11).
func TestRule_GB24_RemovedManagersUnusedInvitesAreRevoked(t *testing.T) {
	e := newInvEnv(t)
	a, other, third := e.create(t, nil), e.create(t, nil), e.create(t, nil)
	newCreator := e.plain
	mk := func(ctx context.Context, id string) (string, string) {
		inv, token, err := e.svc.CreateManagerInvite(ctx, id, nil)
		require.NoError(t, err)
		return inv.ID, token
	}
	unused, token := mk(e.orgCtx, a)
	used, usedToken := mk(e.orgCtx, a)
	_, err := e.accept(fixtures.User(t, e.db, "gb24-joiner", user.RoleUser), usedToken)
	require.NoError(t, err)
	revoked, _ := mk(e.orgCtx, a)
	require.NoError(t, e.svc.RevokeManagerInvite(e.orgCtx, revoked))
	earlier := e.revokedAt(t, revoked)
	e.clk.Advance(time.Hour)
	onOther, otherToken := mk(e.orgCtx, other)
	onThird, _ := mk(e.orgCtx, third)

	// GB-11: the old creator stays on as a manager, so nothing is revoked yet.
	_, err = e.svc.TransferGroupBuy(e.orgCtx, a, newCreator.ID)
	require.NoError(t, err)
	_, err = e.svc.TransferGroupBuy(e.orgCtx, third, newCreator.ID)
	require.NoError(t, err)
	require.Equal(t, 1, e.managerRows(t, a, e.org.ID))
	assert.Nil(t, e.revokedAt(t, unused), "a transfer keeps the old creator as a manager")
	newCtx := fixtures.AuthContext(newCreator)
	newOwn, _ := mk(newCtx, a)

	require.NoError(t, e.svc.RemoveManager(newCtx, a, e.org.ID))

	require.NotNil(t, e.revokedAt(t, unused), "their unused invite for this group buy")
	assert.True(t, e.clk.Now().Equal(*e.revokedAt(t, unused)))
	assert.Nil(t, e.revokedAt(t, used), "a used invite stays as it was")
	assert.NotNil(t, e.row(t, used).UsedAt)
	assert.Equal(t, earlier, e.revokedAt(t, revoked), "an already revoked one keeps its time")
	assert.Nil(t, e.revokedAt(t, onOther), "their invite for a group buy they still create")
	assert.Nil(t, e.revokedAt(t, onThird), "their invite for another group buy they still manage")
	assert.Nil(t, e.revokedAt(t, newOwn), "the new creator's invite")

	// The revoked link is dead like any revoked one.
	late := fixtures.User(t, e.db, "gb24-late", user.RoleUser)
	_, err = e.accept(late, token)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	_, err = e.users.GetManagerInvite(fixtures.AuthContext(late), token)
	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Zero(t, e.managerRows(t, a, late.ID))
	view, err := e.svc.GetGroupBuy(newCtx, a)
	require.NoError(t, err)
	for _, inv := range view.Invites {
		assert.NotEqual(t, unused, inv.ID, "the settings list leaves out a revoked invite")
	}
	_, err = e.users.GetManagerInvite(fixtures.AuthContext(late), otherToken)
	require.NoError(t, err, "an invite of someone who still runs the thing works")

	t.Run("a manager leaving by themself", func(t *testing.T) {
		require.NoError(t, e.svc.RemoveManager(e.orgCtx, third, e.org.ID))
		assert.NotNil(t, e.revokedAt(t, onThird))
		assert.Nil(t, e.revokedAt(t, onOther))
	})
	t.Run("a refused removal revokes nothing", func(t *testing.T) {
		id, _ := mk(newCtx, a)
		fixtures.GroupBuyManager(t, e.db, a, e.manager.ID)
		require.ErrorIs(t, e.svc.RemoveManager(newCtx, a, e.stranger.ID), service.ErrNotFound)
		require.ErrorIs(t, e.svc.RemoveManager(fixtures.AuthContext(e.manager), a, newCreator.ID), service.ErrPermissionDenied)
		assert.Nil(t, e.revokedAt(t, id))
	})
}

func TestPurgeExpiredInvites(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	now := gbStart.Add(100 * inviteDay)
	add := func(name string, expires time.Time) string {
		row := fixtures.ID(name)
		require.NoError(t, e.db.Exec(`INSERT INTO manager_invites (id, token_hash, group_buy_id, created_by, expires_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`, row, auth.HashSecret(name), id, e.org.ID, expires, gbStart).Error)
		return row
	}
	old31 := add("old-31", now.Add(-31*inviteDay))
	exact := add("exact-30", now.Add(-30*inviteDay))
	recent29 := add("recent-29", now.Add(-29*inviteDay))
	future := add("future", now.Add(inviteDay))

	n, err := e.svc.PurgeExpiredInvites(context.Background(), now)
	require.NoError(t, err)
	assert.EqualValues(t, 2, n, "expires_at <= now - 30 days")
	left := func(row string) bool {
		var c int64
		require.NoError(t, e.db.Raw(`SELECT count(*) FROM manager_invites WHERE id = ?`, row).Scan(&c).Error)
		return c == 1
	}
	assert.False(t, left(old31))
	assert.False(t, left(exact))
	assert.True(t, left(recent29))
	assert.True(t, left(future))
	n, err = e.svc.PurgeExpiredInvites(context.Background(), now)
	require.NoError(t, err)
	assert.Zero(t, n)
}

func TestAcceptManagerInvite_ManagesAnythingBecomesTrue(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	_, token := e.invite(t, id)
	ctx := fixtures.AuthContext(e.plain)

	me, err := e.users.GetMe(ctx)
	require.NoError(t, err)
	assert.False(t, me.ManagesAnything)
	_, err = e.accept(e.plain, token)
	require.NoError(t, err)
	me, err = e.users.GetMe(ctx)
	require.NoError(t, err)
	assert.True(t, me.ManagesAnything)
}

func TestAcceptManagerInvite_OnlyOneOfTwoSimultaneousCallsWins(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newInvEnv(t)
	id := e.create(t, nil)
	_, token := e.invite(t, id)
	a, b := e.plain, fixtures.User(t, e.db, "plain-2", user.RoleUser)

	errs := make(chan error, 2)
	for _, u := range []*user.User{a, b} {
		go func() {
			_, err := e.accept(u, token)
			errs <- err
		}()
	}
	e1, e2 := <-errs, <-errs
	assert.True(t, (e1 == nil) != (e2 == nil), "exactly one succeeds: %v / %v", e1, e2)
	assert.Len(t, e.managerIDs(t, id), 1)
}

// insertEventInvite stores an invite for a new event, which no service
// creates yet, and returns its token.
func (e *invEnv) insertEventInvite(t *testing.T, title string) string {
	t.Helper()
	ev := fixtures.Event(t, e.db, "event-"+title, e.org.ID, fixtures.EventRow{Title: title})
	token := "event-token-" + title
	require.NoError(t, e.db.Exec(`INSERT INTO manager_invites (id, token_hash, event_id, created_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, fixtures.ID("inv-"+title), auth.HashSecret(token), ev, e.org.ID, e.clk.Now().Add(inviteDay), e.clk.Now()).Error)
	return token
}

func TestGetManagerInvite_GroupBuyShowsTitleKindAndInviter(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	_, token := e.invite(t, id)

	info, err := e.users.GetManagerInvite(fixtures.AuthContext(e.plain), token)
	require.NoError(t, err)
	assert.Equal(t, user.ManagerInviteKindGroupBuy, info.Kind)
	assert.Equal(t, e.snapshot(t, id).Title, info.Title)
	assert.NotEmpty(t, info.Title)
	require.NotNil(t, info.Inviter)
	assert.Equal(t, e.org.ID, info.Inviter.ID)
	assert.Equal(t, e.org.DisplayName, info.Inviter.DisplayName)
}

func TestGetManagerInvite_EventShowsTitleKindAndInviter(t *testing.T) {
	e := newInvEnv(t)
	token := e.insertEventInvite(t, "聚餐")

	info, err := e.users.GetManagerInvite(fixtures.AuthContext(e.plain), token)
	require.NoError(t, err)
	assert.Equal(t, user.ManagerInviteKindEvent, info.Kind)
	assert.Equal(t, "聚餐", info.Title)
	assert.Equal(t, e.org.ID, info.Inviter.ID)
}

func TestGetManagerInvite_DeadLinksAllAnswerTheSameNotFound(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	ctx := fixtures.AuthContext(e.plain)

	usedID, usedToken := e.invite(t, id)
	_ = usedID
	_, err := e.accept(e.manager, usedToken)
	require.NoError(t, err)
	revokedID, revokedToken := e.invite(t, id)
	require.NoError(t, e.svc.RevokeManagerInvite(e.orgCtx, revokedID))
	_, expiredToken := e.invite(t, id)
	e.clk.Advance(8 * inviteDay)

	var messages []string
	for name, token := range map[string]string{"unknown": "no-such-token", "empty": "", "used": usedToken, "revoked": revokedToken, "expired": expiredToken} {
		info, err := e.users.GetManagerInvite(ctx, token)
		require.ErrorIs(t, err, service.ErrNotFound, name)
		assert.Nil(t, info, name)
		assert.Empty(t, reasonOf(err), name)
		messages = append(messages, err.Error())
	}
	for _, m := range messages {
		assert.Equal(t, messages[0], m, "the message never tells which case it was")
	}
}

func TestGetManagerInvite_NeedsLogin(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	_, token := e.invite(t, id)

	_, err := e.users.GetManagerInvite(context.Background(), token)
	require.ErrorIs(t, err, service.ErrUnauthorized)
}

func TestGetManagerInvite_LookingUpDoesNotUseTheInviteUp(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	inviteID, token := e.invite(t, id)
	ctx := fixtures.AuthContext(e.plain)

	for range 2 {
		_, err := e.users.GetManagerInvite(ctx, token)
		require.NoError(t, err)
	}
	row := e.row(t, inviteID)
	assert.Nil(t, row.UsedAt)
	assert.Nil(t, row.RevokedAt)

	_, err := e.accept(e.plain, token)
	require.NoError(t, err, "accepting still works after two lookups")
	assert.Equal(t, []string{e.plain.ID}, e.managerIDs(t, id))
}

func TestListInvites_StatementCountDoesNotGrowWithInvites(t *testing.T) {
	e := newInvEnv(t)
	id := e.create(t, nil)
	n := countStatements(t, e.db)
	// Every invite is used, by someone else each time, so each row has a member to load.
	addUsed := func(from, to int) {
		for i := from; i < to; i++ {
			invID, _ := e.invite(t, id)
			member := fixtures.User(t, e.db, "invitee-"+string(rune('a'+i)), user.RoleUser)
			require.NoError(t, e.db.Exec(`UPDATE manager_invites SET used_at = ?, used_by = ? WHERE id = ?`, gbStart, member.ID, invID).Error)
		}
	}
	measure := func(want int) int64 {
		before := n.Load()
		v, err := e.svc.GetGroupBuy(e.orgCtx, id)
		statements := n.Load() - before
		require.NoError(t, err)
		require.Len(t, v.Invites, want)
		for _, inv := range v.Invites {
			require.NotNil(t, inv.UsedBy)
			assert.NotEmpty(t, inv.UsedBy.DisplayName)
		}
		return statements
	}
	addUsed(0, 1)
	one := measure(1)
	addUsed(1, 5)
	five := measure(5)
	assert.Equal(t, one, five, "the same number of statements for 1 and for 5 invites")
}
