package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// proposalTodos is the caller's to-dos about proposals, each as group buy,
// title and count.
func (sh *shop) proposalTodos(t *testing.T, who *user.User) []service.Todo {
	t.Helper()
	got, err := service.NewHomeService(sh.svc, nil).GetMyTodos(fixtures.AuthContext(who))
	require.NoError(t, err)
	var out []service.Todo
	for _, todo := range got {
		if todo.Kind == groupbuy.TodoReviewProposals {
			out = append(out, *todo)
		}
	}
	return out
}

func review(sh *shop, n int) service.Todo {
	return service.Todo{Kind: groupbuy.TodoReviewProposals, GroupBuyID: sh.gb.ID, Title: sh.gb.Title, Count: n}
}

func TestRule_PX36_ProposalsToReview(t *testing.T) {
	sh := proxyOpen(t)
	helper := fixtures.User(t, sh.db, "helper", user.RoleUser)
	admin := fixtures.User(t, sh.db, "admin", user.RoleSysAdmin)
	// A second group buy of another creator, which the helper does not run.
	other := newShopIn(t, sh.db, "other")
	other.exec(t, `UPDATE group_buys SET proposals_open = true WHERE id = ?`, other.gb.ID)
	other.exec(t, `UPDATE group_buys SET created_at = created_at + interval '1 hour' WHERE id = ?`, other.gb.ID)
	sh.exec(t, `INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`, sh.gb.ID, helper.ID)

	_, a := sh.buyer(t)
	_, b := other.buyer(t)
	assert.Empty(t, sh.proposalTodos(t, sh.org), "nothing proposed")
	first, second := sh.mustPropose(t, a), sh.mustPropose(t, a)
	sh.mustPropose(t, a)
	theirs := other.mustPropose(t, b)

	for name, who := range map[string]*user.User{"creator": sh.org, "manager": helper} {
		assert.Equal(t, []service.Todo{review(sh, 3)}, sh.proposalTodos(t, who), name)
	}
	assert.Equal(t, []service.Todo{review(other, 1)}, sh.proposalTodos(t, other.org))
	assert.Empty(t, sh.proposalTodos(t, admin), "a system admin who runs neither")
	sh.exec(t, `INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`, other.gb.ID, sh.org.ID)
	assert.Equal(t, []service.Todo{review(other, 1), review(sh, 3)}, sh.proposalTodos(t, sh.org), "newest group buy first")

	counts := func(want int) {
		t.Helper()
		assert.Equal(t, []service.Todo{review(sh, want)}, sh.proposalTodos(t, helper))
		managed, _, err := sh.svc.ListManagerGroupBuys(fixtures.AuthContext(helper), false, 10, 0)
		require.NoError(t, err)
		require.Len(t, managed, 1)
		assert.Equal(t, want, managed[0].PendingProposalCount, "the list of what one runs")
		sum, err := sh.svc.GetSpecSummary(fixtures.AuthContext(helper), sh.gb.ID)
		require.NoError(t, err)
		assert.Equal(t, want, sum.PendingProposalCount, "the overview")
	}
	counts(3)
	sh.accept(t, first)
	counts(2)
	sh.reject(t, second)
	counts(1)

	// Closed group buys are still reviewed, archived ones are not (PX-08).
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	counts(1)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	assert.Empty(t, sh.proposalTodos(t, helper))
	assert.Equal(t, []service.Todo{review(other, 1)}, sh.proposalTodos(t, sh.org))
	sum, err := sh.svc.GetSpecSummary(fixtures.AuthContext(helper), sh.gb.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, sum.PendingProposalCount, "still waiting, though nobody can decide it")

	require.NoError(t, other.svc.WithdrawMyProposal(b, theirs.ID))
	assert.Empty(t, sh.proposalTodos(t, other.org), "withdrawn")
}

// The to-do comes after the payments to confirm.
func TestRule_PX36_AfterPaymentsToConfirm(t *testing.T) {
	sh := proxyOpen(t)
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(25))
	sh.mustPropose(t, ctx)
	got, err := service.NewHomeService(sh.svc, nil).GetMyTodos(sh.orgCtx)
	require.NoError(t, err)
	var kinds []groupbuy.TodoKind
	for _, todo := range got {
		kinds = append(kinds, todo.Kind)
	}
	assert.Equal(t, []groupbuy.TodoKind{groupbuy.TodoConfirmPayments, groupbuy.TodoReviewProposals}, kinds)
}
