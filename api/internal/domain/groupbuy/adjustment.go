package groupbuy

import (
	"strings"

	"github.com/hatsubosi/buygo/api/internal/domain/money"
)

// MaxAdjustmentLabelRunes is the longest label an adjustment may have, as
// the table's CHECK.
const MaxAdjustmentLabelRunes = 100

// CheckAdjustment validates a manager's adjustment (AJ-05) and returns the
// label as stored: trimmed, required, at most MaxAdjustmentLabelRunes; the
// amount may be positive or negative but not 0. Errors are InvalidArgument.
func CheckAdjustment(label string, amount int64) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return "", invalid("請填加減項的說明")
	}
	if err := CheckRunes("說明", label, MaxAdjustmentLabelRunes); err != nil {
		return "", err
	}
	if amount == 0 {
		return "", invalid("加減項的金額不能是 0")
	}
	if err := money.CheckAmount("加減項的金額", amount); err != nil {
		return "", err
	}
	return label, nil
}

// AdjustmentWrite is what an adjustment change writes: a new one, an edit,
// or a deletion, each on the order whose row the write holds locked.
type AdjustmentWrite struct {
	Insert   *Adjustment
	Update   *Adjustment
	DeleteID string
	// Notices, when set, is recorded with the write.
	Notices OrderNotices
}

// FindAdjustment returns o's adjustment with the ID, or nil.
func (o *Order) FindAdjustment(id string) *Adjustment {
	for _, a := range o.Adjustments {
		if a.ID == id {
			return a
		}
	}
	return nil
}
