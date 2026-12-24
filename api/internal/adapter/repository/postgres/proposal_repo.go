package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// lockShared takes the group buy row FOR SHARE, as every write of proposers
// and proposals does first (algorithms.md, layer 1a), and loads it.
func lockShared(tx *gorm.DB, groupBuyID string) (*groupbuy.GroupBuy, error) {
	var locked []string
	if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, groupBuyID).Scan(&locked).Error; err != nil {
		return nil, err
	}
	if len(locked) == 0 {
		return nil, domainerr.ErrNotFound
	}
	return getGroupBuy(tx, groupBuyID)
}

type contactRow struct {
	ContactPlatform string
	ContactHandle   string
	NoticeAgreedAt  *time.Time
}

// readContact runs a query for one contactRow; nil when there is no row.
func readContact(tx *gorm.DB, sql string, args ...any) (*groupbuy.ProposerContact, error) {
	var rows []contactRow
	if err := tx.Raw(sql, args...).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return nil, err
	}
	return &groupbuy.ProposerContact{Platform: rows[0].ContactPlatform, Handle: rows[0].ContactHandle,
		NoticeAgreedAt: rows[0].NoticeAgreedAt}, nil
}

const (
	orderContactSQL = `SELECT contact_platform, contact_handle, notice_agreed_at FROM orders WHERE group_buy_id = ? AND user_id = ?`
	proposerSQL     = `SELECT contact_platform, contact_handle, notice_agreed_at FROM proposers WHERE group_buy_id = ? AND user_id = ?`
)

// Propose stores a new proposal; see groupbuy.Repository.
func (r *GroupBuyRepository) Propose(ctx context.Context, groupBuyID, userID string, now time.Time,
	prepare func(gb *groupbuy.GroupBuy, order *groupbuy.ProposerContact) (*groupbuy.ProposerContact, error),
	decide func(gb *groupbuy.GroupBuy, state groupbuy.ProposeState) (*groupbuy.ProposerContact, *groupbuy.Proposal, error),
) (*groupbuy.Proposal, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Proposal
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if gb, err = lockShared(tx, groupBuyID); err != nil {
			return err
		}
		var st groupbuy.ProposeState
		if st.Order, err = readContact(tx, orderContactSQL, groupBuyID, userID); err != nil {
			return err
		}
		seed, err := prepare(gb, st.Order)
		if err != nil {
			return err
		}
		if seed != nil {
			if err := tx.Exec(`INSERT INTO proposers (group_buy_id, user_id, contact_platform, contact_handle, notice_agreed_at, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				groupBuyID, userID, seed.Platform, seed.Handle, seed.NoticeAgreedAt, now, now).Error; err != nil {
				return err
			}
		}
		// One member's proposals queue here (PX-05, PX-06): the counts below
		// see every one committed before the lock was given.
		if st.Row, err = readContact(tx, proposerSQL+` FOR UPDATE`, groupBuyID, userID); err != nil {
			return err
		}
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM users WHERE id = ? AND deleted_at IS NOT NULL)`, userID).Scan(&st.Deleted).Error; err != nil {
			return err
		}
		var counts struct{ Pending, Total int }
		if err := tx.Raw(`SELECT count(*) FILTER (WHERE status = 'pending') AS pending, count(*) AS total
			FROM proposals WHERE group_buy_id = ? AND user_id = ?`, groupBuyID, userID).Scan(&counts).Error; err != nil {
			return err
		}
		st.Pending, st.Total = counts.Pending, counts.Total
		row, p, err := decide(gb, st)
		if err != nil {
			return err
		}
		if row != nil {
			if err := tx.Exec(`UPDATE proposers SET contact_platform = ?, contact_handle = ?, notice_agreed_at = ?, updated_at = ?
				WHERE group_buy_id = ? AND user_id = ?`, row.Platform, row.Handle, row.NoticeAgreedAt, now, groupBuyID, userID).Error; err != nil {
				return err
			}
		}
		if err := tx.Omit("Proposer").Create(model.FromDomainProposal(p)).Error; err != nil {
			return err
		}
		stored, err = getProposal(tx, p.ID)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// proposalColumns adds what is computed to a proposal's own columns: an
// accepted one is cancelled when its member's order holds nothing of its
// product (PX-17), and converted when that product is listed (PX-33).
const proposalColumns = `proposals.*,
	proposals.status = 'accepted' AND NOT EXISTS (SELECT 1 FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE o.group_buy_id = proposals.group_buy_id AND o.user_id = proposals.user_id
			AND i.product_id = proposals.product_id) AS cancelled,
	proposals.status = 'accepted' AND EXISTS (SELECT 1 FROM products pd
		WHERE pd.id = proposals.product_id AND pd.proposed_by IS NULL) AS converted`

func getProposal(db *gorm.DB, id string) (*groupbuy.Proposal, error) {
	var rows []*model.Proposal
	if err := db.Select(proposalColumns).Preload("Proposer").Where("id = ?", id).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, domainerr.ErrNotFound
	}
	return rows[0].ToDomain(), nil
}

// lockProposal takes the proposal's group buy FOR SHARE and then the
// proposal FOR UPDATE (algorithms.md, layers 1 and 1a).
func lockProposal(tx *gorm.DB, id string) (*groupbuy.GroupBuy, *groupbuy.Proposal, error) {
	var gbIDs []string
	if err := tx.Raw(`SELECT group_buy_id FROM proposals WHERE id = ?`, id).Scan(&gbIDs).Error; err != nil {
		return nil, nil, err
	}
	if len(gbIDs) == 0 {
		return nil, nil, domainerr.ErrNotFound
	}
	gb, err := lockShared(tx, gbIDs[0])
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	if err := tx.Raw(`SELECT id FROM proposals WHERE id = ? FOR UPDATE`, id).Scan(&ids).Error; err != nil {
		return nil, nil, err
	}
	p, err := getProposal(tx, id)
	return gb, p, err
}

// EditProposal rewrites a pending proposal; see groupbuy.Repository.
func (r *GroupBuyRepository) EditProposal(ctx context.Context, id string,
	change func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error,
) (*groupbuy.Proposal, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Proposal
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p *groupbuy.Proposal
		var err error
		if gb, p, err = lockProposal(tx, id); err != nil {
			return err
		}
		read := p.Version
		if err := change(gb, p); err != nil {
			return err
		}
		res := tx.Model(&model.Proposal{}).Where("id = ? AND status = 'pending' AND version = ?", id, read).
			Select("URL", "Name", "SpecName", "PriceOriginal", "Quantity", "Note", "Version", "UpdatedAt").
			UpdateColumns(model.FromDomainProposal(p))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		stored, err = getProposal(tx, id)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// WithdrawProposal deletes a pending proposal; see groupbuy.Repository.
func (r *GroupBuyRepository) WithdrawProposal(ctx context.Context, id string,
	check func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error,
) error {
	return txError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gb, p, err := lockProposal(tx, id)
		if err != nil {
			return err
		}
		if err := check(gb, p); err != nil {
			return err
		}
		res := tx.Exec(`DELETE FROM proposals WHERE id = ? AND status = 'pending'`, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		return nil
	}))
}

// MemberProposals lists a page of one member's proposals, newest first, and
// counts them.
func (r *GroupBuyRepository) MemberProposals(ctx context.Context, groupBuyID, userID string, limit, offset int) ([]*groupbuy.Proposal, int, error) {
	db := r.db.WithContext(ctx)
	mine := func() *gorm.DB {
		return db.Model(&model.Proposal{}).Where("group_buy_id = ? AND user_id = ?", groupBuyID, userID)
	}
	var total int64
	if err := mine().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []*model.Proposal
	if err := mine().Select(proposalColumns).Preload("Proposer").Order("created_at DESC, id").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return model.ProposalsToDomain(rows), int(total), nil
}

// ProposerContacts reads the member's proposers row and their order's contact.
func (r *GroupBuyRepository) ProposerContacts(ctx context.Context, groupBuyID, userID string) (*groupbuy.ProposerContact, *groupbuy.ProposerContact, error) {
	db := r.db.WithContext(ctx)
	row, err := readContact(db, proposerSQL, groupBuyID, userID)
	if err != nil {
		return nil, nil, err
	}
	order, err := readContact(db, orderContactSQL, groupBuyID, userID)
	return row, order, err
}

// GroupBuyProposals lists a page of the group buy's proposals in status (all
// when 0): the waiting ones first, oldest first, then the others by when they
// were decided, newest first. It also counts them, and the waiting ones.
func (r *GroupBuyRepository) GroupBuyProposals(ctx context.Context, groupBuyID string, status groupbuy.ProposalStatus, limit, offset int) ([]*groupbuy.Proposal, int, int, error) {
	db := r.db.WithContext(ctx)
	of := func() *gorm.DB {
		q := db.Model(&model.Proposal{}).Where("group_buy_id = ?", groupBuyID)
		if status != 0 {
			q = q.Where("status = ?", model.ProposalStatusText(status))
		}
		return q
	}
	var total, pending int64
	if err := of().Count(&total).Error; err != nil {
		return nil, 0, 0, err
	}
	if err := db.Model(&model.Proposal{}).Where("group_buy_id = ? AND status = 'pending'", groupBuyID).Count(&pending).Error; err != nil {
		return nil, 0, 0, err
	}
	var rows []*model.Proposal
	if err := of().Select(proposalColumns).Preload("Proposer").
		Order("(status <> 'pending'), CASE WHEN status = 'pending' THEN created_at END, decided_at DESC, id").
		Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, 0, err
	}
	return model.ProposalsToDomain(rows), int(total), int(pending), nil
}
