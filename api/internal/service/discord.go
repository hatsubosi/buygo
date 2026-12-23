package service

import (
	"context"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// webhookRequest is what setting a webhook checks before it looks anything
// up: who asks, whether the site has channels, and the address. An access
// token may not (TK-05): the address decides where data goes. It returns the
// caller and the address to store, "" to clear it. No error quotes the input.
func webhookRequest(ctx context.Context, on bool, url string) (caller, string, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return caller{}, "", err
	}
	if !on {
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
