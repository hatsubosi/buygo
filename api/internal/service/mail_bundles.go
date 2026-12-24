package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

func isBundleKind(k notify.Kind) bool {
	return k == notify.KindBundleSettled || k == notify.KindBundleOwner
}

// bundleLetter is bundleEntry of one row.
func (s *MailService) bundleLetter(ctx context.Context, r notify.Row) (*entry, error) {
	e, _, err := s.bundleEntry(ctx, []notify.Row{r})
	return e, err
}

// bundleEntry writes one entry from the bundle_settled and bundle_owner rows
// among rows, which are of one order, and returns the IDs of those that still
// hold; nil when none does. A bundle both rows name counts once. A bundle has
// its number only when the entry is about one, as each product numbers its
// own from 1.
func (s *MailService) bundleEntry(ctx context.Context, rows []notify.Row) (*entry, map[string]bool, error) {
	var ids []string
	for _, r := range rows {
		if isBundleKind(r.Kind) {
			ids = appendNew(ids, r.SubjectID)
		}
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	facts, err := s.outbox.Bundles(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	holding := map[string]bool{}
	var about, appointed, fell []string
	var o *owed
	unsettled := false
	for _, r := range rows {
		f, ok := facts[r.SubjectID]
		if !isBundleKind(r.Kind) || !ok || f.OwnerID != r.UserID || f.Failed || f.Closed {
			continue
		}
		mine, err := s.owedBy(ctx, r.ContextID, r.UserID)
		if err != nil {
			return nil, nil, err
		}
		if mine == nil || mine.order == nil {
			continue
		}
		pieces, _, err := mine.gb.FallenIn(mine.order, []string{f.ID})
		if err != nil {
			return nil, nil, err
		}
		if r.Kind == notify.KindBundleSettled && (!f.Settled || pieces == 0) {
			continue
		}
		o, holding[r.ID] = mine, true
		about = appendNew(about, f.ID)
		if pieces > 0 {
			fell = appendNew(fell, f.ID)
		}
		if r.Kind == notify.KindBundleOwner {
			appointed = appendNew(appointed, f.ID)
			unsettled = unsettled || !f.Settled
		}
	}
	if o == nil {
		return nil, nil, nil
	}
	pieces, amount, err := o.gb.FallenIn(o.order, fell)
	if err != nil {
		return nil, nil, err
	}

	one := len(about) == 1
	fallen := ""
	if len(fell) > 0 {
		given := fmt.Sprintf("%d 個子項目沒有人認領，已經歸你，共 %s。", pieces, twd(amount))
		switch {
		case !one:
			fallen = fmt.Sprintf("你當主人的套組裡，有 %d 套共 %s", len(fell), given)
		case len(appointed) > 0:
			fallen = "這一套有 " + given
		default:
			fallen = fmt.Sprintf("你當主人的第 %d 套有 %s", facts[about[0]].Number, given)
		}
	}
	var lines []string
	what := "你是一套套組的主人"
	if len(appointed) > 0 {
		line := fmt.Sprintf("主辦人請你當 %d 套套組的主人。", len(appointed))
		if one {
			line = fmt.Sprintf("主辦人請你當第 %d 套的主人。", facts[about[0]].Number)
		}
		switch {
		case one && unsettled:
			line += "截止時沒有人認領的子項目會歸你，也由你付這部分的錢。"
		case unsettled:
			line += "還沒結算的，截止時沒有人認領的子項目會歸你，也由你付這部分的錢。"
		case one:
			line, fallen = line+fallen, ""
		}
		lines = append(lines, line, "登入而且看得到這個團購的人，會看到你是主人。")
	}
	if fallen != "" {
		lines = append(lines, fallen)
	}
	if len(fell) > 0 {
		what = "有子項目歸到你名下"
	}
	if !one {
		lines = append(lines, "是哪幾套，登入後在「我的訂單」看得到。")
	}
	asked, due, err := todos(o)
	if err != nil {
		return nil, nil, err
	}
	if slices.Contains(asked, groupbuy.TodoPayDifference) {
		lines = append(lines, amountLine(due))
	}
	return s.orderEntry(o, what, lines...), holding, nil
}
