package service

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// webhookRequest is what setting a webhook checks before it looks anything
// up: who asks, whether the site has channels, and the address. An access
// token may not (TK-05): the address decides where data goes. With channels
// off a stored address can still be cleared, none set. It returns the
// caller and the address to store, "" to clear it. No error quotes the input.
func webhookRequest(ctx context.Context, on bool, url string) (caller, string, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return caller{}, "", err
	}
	if !on && url != "" {
		return caller{}, "", failed("這個網站沒有開啟 Discord 頻道通知")
	}
	if url != "" {
		canonical, ok := notify.ParseWebhook(url)
		if !ok {
			return caller{}, "", invalid("這不是 Discord 的 webhook 網址；請在頻道設定的「整合」裡複製完整的網址")
		}
		url = canonical
	}
	return caller{id: userID, role: role, ok: true}, url, nil
}

// SetDiscordWebhook sets the channel a group buy posts to, "" for none
// (NT-25). The creator and managers may; an archived one does not change.
func (s *GroupBuyService) SetDiscordWebhook(ctx context.Context, id, url string) (*GroupBuyView, error) {
	c, url, err := webhookRequest(ctx, s.discordOn, url)
	if err != nil {
		return nil, err
	}
	updated, err := s.repo.SetDiscordWebhook(ctx, id, url, func(gb *groupbuy.GroupBuy) error {
		if err := manageCheck(c, gb); err != nil {
			return err
		}
		if gb.Status == groupbuy.GroupBuyStatusArchived {
			return failed("團購已封存，請先還原成已截止")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, groupbuy.AccessManage), nil
}

// SetDiscordWebhook is the same for an event.
func (s *EventService) SetDiscordWebhook(ctx context.Context, id, url string) (*EventView, error) {
	c, url, err := webhookRequest(ctx, s.discordOn, url)
	if err != nil {
		return nil, err
	}
	updated, err := s.repo.SetDiscordWebhook(ctx, id, url, func(ev *event.Event) error {
		if err := manageCheck(c, ev); err != nil {
			return err
		}
		if ev.Status == lifecycle.Archived {
			return failed("活動已封存，請先還原成已截止")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, event.AccessManage), nil
}

// ChannelTester posts the test message of a group buy or event to its stored
// channel (NT-32); ChannelService is it.
type ChannelTester interface {
	SendTest(ctx context.Context, id string) error
}

// testRequest is what a test send checks before it looks anything up: who
// asks, not with an access token (TK-05), and whether the site has channels.
func testRequest(ctx context.Context, on bool) (caller, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return caller{}, err
	}
	if !on {
		return caller{}, failed("這個網站沒有開啟 Discord 頻道通知")
	}
	return caller{id: userID, role: role, ok: true}, nil
}

// SendDiscordTest posts one test message to the group buy's channel (NT-32).
// Who may is as for setting the address. When SendTest returned no error it
// reads the group buy again and answers with that.
func (s *GroupBuyService) SendDiscordTest(ctx context.Context, id string) (*GroupBuyView, error) {
	c, err := testRequest(ctx, s.discordOn && s.tester != nil)
	if err != nil {
		return nil, err
	}
	gb, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := manageCheck(c, gb); err != nil {
		return nil, err
	}
	if gb.Status == groupbuy.GroupBuyStatusArchived {
		return nil, failed("團購已封存，請先還原成已截止")
	}
	if err := s.tester.SendTest(ctx, id); err != nil {
		return nil, err
	}
	if gb, err = s.repo.GetByID(ctx, id); err != nil {
		return nil, err
	}
	return s.view(gb, c, groupbuy.AccessManage), nil
}

// SendDiscordTest is the same for an event.
func (s *EventService) SendDiscordTest(ctx context.Context, id string) (*EventView, error) {
	c, err := testRequest(ctx, s.discordOn && s.tester != nil)
	if err != nil {
		return nil, err
	}
	ev, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := manageCheck(c, ev); err != nil {
		return nil, err
	}
	if ev.Status == lifecycle.Archived {
		return nil, failed("活動已封存，請先還原成已截止")
	}
	if err := s.tester.SendTest(ctx, id); err != nil {
		return nil, err
	}
	if ev, err = s.repo.GetByID(ctx, id); err != nil {
		return nil, err
	}
	return s.view(ev, c, event.AccessManage), nil
}

// announceStatus says what a status change is news of to the channel: it
// opened, or it closed (NT-26). from is the status it had in effect,
// storedOpen whether it was stored as open: one whose deadline passed is
// closed in effect, and closing it by hand says so once for that deadline,
// for as long after it as the scan would.
func announceStatus(announce func(notify.Pending, bool), id string, from, to lifecycle.Status, storedOpen bool, deadline *time.Time, now time.Time) {
	switch {
	case to == lifecycle.Open:
		announce(notify.Post(notify.KindDiscordOpened, id, now), false)
	case to == lifecycle.Closed && from == lifecycle.Open:
		announce(notify.Post(notify.KindDiscordClosed, id, now), false)
	case to == lifecycle.Closed && storedOpen && deadline != nil && now.Sub(*deadline) <= notify.ClosedPostedWithin:
		announce(notify.Post(notify.KindDiscordClosed, id, now), true)
	}
}
