package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// failDeletes makes every DELETE on the tables fail until the test ends.
func failDeletes(t *testing.T, db *gorm.DB, tables ...string) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE FUNCTION refuse_delete() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'no delete from %', TG_TABLE_NAME; END $$`).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec(`DROP FUNCTION refuse_delete() CASCADE`).Error) })
	for _, table := range tables {
		require.NoError(t, db.Exec(`CREATE TRIGGER refuse_delete BEFORE DELETE ON `+table+
			` FOR EACH STATEMENT EXECUTE FUNCTION refuse_delete()`).Error)
	}
}

// One clearing that fails does not stop the others, and each is reported.
func TestRule_NT14_PurgeGoesOn(t *testing.T) {
	e := newAddrEnv(t)
	now := e.clk.Now()
	e.confirmationRow(t, "gone", "p@example.com")
	e.exec(t, `UPDATE email_changes SET expires_at = ?`, now)
	failDeletes(t, e.db, "notifications", "mail_sends")
	n, err := e.repo.Purge(context.Background(), now)
	assert.ErrorContains(t, err, "no delete from notifications")
	assert.ErrorContains(t, err, "no delete from mail_sends")
	assert.EqualValues(t, 1, n, "the expired change still went")
}

// A write the database gives up on at commit is a conflict to try again, as
// for the other writes.
func TestManagementWrites_AbortedIsConflict(t *testing.T) {
	type write func(t *testing.T, e *evEnv, k runKind, id string) error
	for name, c := range map[string]struct {
		table, event string
		write        write
	}{
		"settings": {"{table}", "UPDATE", func(t *testing.T, e *evEnv, k runKind, id string) error {
			if k.table == "events" {
				_, err := e.events.UpdateEvent(e.orgCtx, id, inputOf(e.eventRow(t, id)))
				return err
			}
			_, _, err := e.svc.UpdateGroupBuy(e.orgCtx, id, withSettings(nil))
			return err
		}},
		"status": {"{table}", "UPDATE", func(t *testing.T, e *evEnv, k runKind, id string) error {
			if k.table == "events" {
				_, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Archived, nil, false)
				return err
			}
			_, err := e.svc.UpdateGroupBuyStatus(e.orgCtx, id, groupbuy.GroupBuyStatusArchived, nil, false)
			return err
		}},
		"transfer": {"{table}", "UPDATE", func(t *testing.T, e *evEnv, k runKind, id string) error {
			return k.transfer(e, e.orgCtx, id, e.plain.ID)
		}},
		"add managers": {"{managers}", "INSERT", func(t *testing.T, e *evEnv, k runKind, id string) error {
			return k.add(e, e.orgCtx, id, fixtures.ID("fav-a"))
		}},
	} {
		for _, k := range runKinds {
			t.Run(k.name+" "+name, func(t *testing.T) {
				e := newMailingEvEnv(t)
				id := k.create(t, e)
				favorites(t, e, e.org.ID, 1)
				if name == "status" {
					require.NoError(t, e.db.Exec(`UPDATE `+k.table+` SET status = 'closed' WHERE id = ?`, id).Error)
				}
				table := map[string]string{"{table}": k.table, "{managers}": k.managers}[c.table]
				abortCommits(t, e.db, table, c.event)
				assert.ErrorIs(t, c.write(t, e, k, id), domainerr.ErrAborted)
			})
		}
	}
}

// abortCommits makes every transaction that did event on table fail to commit
// with a serialization failure until the test ends.
func abortCommits(t *testing.T, db *gorm.DB, table, event string) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE FUNCTION abort_commit() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'give up' USING ERRCODE = '40001'; END $$`).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec(`DROP FUNCTION abort_commit() CASCADE`).Error) })
	require.NoError(t, db.Exec(`CREATE CONSTRAINT TRIGGER abort_commit AFTER `+event+` ON `+table+
		` DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION abort_commit()`).Error)
}

// Addresses are plain ASCII for now: a character nobody sees, or a domain
// written in another alphabet in either of its forms, would make twins of one
// mailbox that are counted apart. An IP address is no domain.
func TestRule_NT10_ASCIIAddressesOnly(t *testing.T) {
	bad := []string{
		"用戶@example.com", "é@example.com",
		"a@例え.example.com", "a@xn--r8jz45g.example.com", "a@mail.XN--R8JZ45G.example.org", // IDN, both forms
		"a@exe\u0301mple.com", // NFD
		"a@ｅｘａｍｐｌｅ.com",       // fullwidth
		"a@127.0.0.1", "a@example.123",
		// The last label is letters only, so no spelling of a number.
		"a@0x7f.0x0.0x0.0x1", "a@0x7f.1", "a@127.0.0.0x1", "a@example.c0m", "a@example.com1",
		// Names that stay on this machine or this network, or lead nowhere.
		"a@localhost", "a@mail.localhost", "a@mail.local", "a@mail.localdomain",
		"a@mail.internal", "a@mail.invalid", "a@Mail.LOCAL",
		"a@example.com.",                   // no empty last label
		"a@example..com", "a@.example.com", // nor any other
	}
	for _, r := range []rune{0x200B, 0x200C, 0x200D, 0x2060, 0xFEFF, 0x00AD, 0x180E, 0xFE0F, 0x034F, 0xE0041} {
		bad = append(bad, "a"+string(r)+"@example.com", "a@exa"+string(r)+"mple.com")
	}
	for _, address := range bad {
		assert.ErrorIs(t, notify.CheckAddress(address), domainerr.ErrInvalidArgument, "%+q", address)
	}
	assert.ErrorContains(t, notify.CheckAddress("a@例え.example.com"), "英文")
	assert.ErrorContains(t, notify.CheckAddress("a@xn--r8jz45g.example.com"), "英文")
	for _, ok := range []string{"a.b+c_d-e@example.com", "a@123.example.com", "a@1a.example.org",
		"a@local.example.net", "a@localhost.example.com"} {
		assert.NoError(t, notify.CheckAddress(ok), ok)
	}
}
