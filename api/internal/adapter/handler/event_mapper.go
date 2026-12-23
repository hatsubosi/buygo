package handler

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// fromProtoEventInput passes an event to the service as sent; the service
// checks it.
func fromProtoEventInput(s *v1.EventSettings, items []*v1.EventItemInput, discounts []*v1.EventDiscount) service.EventInput {
	in := service.EventInput{}
	if s != nil {
		in.Settings = service.EventSettingsInput{
			Title:                s.Title,
			Description:          s.Description,
			CoverImageKey:        s.CoverImageKey,
			Location:             s.Location,
			TimeZone:             s.TimeZone,
			RegistrationDeadline: toTime(s.RegistrationDeadline),
			AllowModification:    s.AllowModification,
			NoticeText:           s.NoticeText,
			Visibility:           fromProtoVisibility(s.Visibility),
		}
		if s.StartTime != nil {
			in.Settings.StartTime = s.StartTime.AsTime()
		}
		if s.EndTime != nil {
			in.Settings.EndTime = s.EndTime.AsTime()
		}
		in.Settings.OrganizerContacts, in.Settings.OrganizerVisibility = fromProtoOrganizerContacts(s.OrganizerContacts)
		if s.Payment != nil {
			in.Settings.Payment = &service.PaymentSettingsInput{
				CashEnabled:          s.Payment.CashEnabled,
				TransferEnabled:      s.Payment.TransferEnabled,
				TransferInstructions: s.Payment.TransferInstructions,
			}
		}
	}
	for _, it := range items {
		if it == nil {
			continue
		}
		in.Items = append(in.Items, service.EventItemInput{
			ID:              it.Id,
			Name:            it.Name,
			Price:           it.Price,
			StartTime:       toTime(it.StartTime),
			EndTime:         toTime(it.EndTime),
			MinParticipants: intOf(it.MinParticipants),
			MaxParticipants: intOf(it.MaxParticipants),
			AllowMultiple:   it.AllowMultiple,
		})
	}
	for _, d := range discounts {
		if d == nil {
			continue
		}
		in.Discounts = append(in.Discounts, service.EventDiscountInput{MinDistinctItems: int(d.MinDistinctItems), DiscountAmount: d.DiscountAmount})
	}
	return in
}

func intOf(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func int32Of(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := safeIntToInt32(*v)
	return &n
}

// toProtoEvent writes an event as the service prepared it for the caller;
// what the caller may not see is already blank.
func toProtoEvent(v *service.EventView, img image.PublicBase) *v1.Event {
	if v == nil || v.Event == nil {
		return nil
	}
	ev := v.Event
	var deadline *timestamppb.Timestamp
	if ev.RegistrationDeadline != nil {
		deadline = timestamppb.New(*ev.RegistrationDeadline)
	}
	out := &v1.Event{
		Id: ev.ID,
		Settings: &v1.EventSettings{
			Title:                ev.Title,
			Description:          ev.Description,
			CoverImageKey:        ev.CoverImageKey,
			StartTime:            timestamppb.New(ev.StartTime),
			EndTime:              timestamppb.New(ev.EndTime),
			Location:             ev.Location,
			TimeZone:             ev.TimeZone,
			RegistrationDeadline: deadline,
			AllowModification:    ev.AllowModification,
			NoticeText:           ev.NoticeText,
			Payment: &v1.PaymentSettings{
				CashEnabled:          ev.CashEnabled,
				TransferEnabled:      ev.TransferEnabled,
				TransferInstructions: ev.TransferInstructions,
			},
			OrganizerContacts: toProtoOrganizerContacts(ev.OrganizerContacts),
			Visibility:        toProtoVisibility(ev.Visibility),
		},
		Status:          toProtoLifecycleStatus(ev.Status),
		EffectiveStatus: toProtoLifecycleStatus(v.EffectiveStatus),
		Creator:         toProtoUserRef(ev.Creator),
		CoverImageUrl:   img.URL(ev.CoverImageKey, ""),
		CreatedAt:       timestamppb.New(ev.CreatedAt),
		CanManage:       v.CanManage,
		IsCreator:       v.IsCreator,
		ItemCount:       safeIntToInt32(len(ev.Items)),
	}
	if v.CanManage {
		for _, m := range ev.Managers {
			out.Managers = append(out.Managers, toProtoUserRef(m))
		}
		for _, inv := range v.Invites {
			out.Invites = append(out.Invites, toProtoManagerInvite(inv))
		}
		out.RegistrationCount = safeIntToInt32(v.RegistrationCount)
		out.PendingPaymentCount = safeIntToInt32(v.PendingPaymentCount)
		out.MailEnabled = v.MailEnabled
		out.DiscordEnabled = v.DiscordEnabled
		out.DiscordWebhookSet, out.DiscordWebhookFailed = v.Event.DiscordSet, v.Event.DiscordFailed
		if ev.UnpaidRemindedAt != nil {
			out.UnpaidRemindedAt = timestamppb.New(*ev.UnpaidRemindedAt)
		}
	}
	return out
}

func toProtoEventItems(items []*event.Item) []*v1.EventItem {
	out := make([]*v1.EventItem, 0, len(items))
	for _, it := range items {
		var start, end *timestamppb.Timestamp
		if it.StartTime != nil {
			start = timestamppb.New(*it.StartTime)
		}
		if it.EndTime != nil {
			end = timestamppb.New(*it.EndTime)
		}
		out = append(out, &v1.EventItem{
			Id:                 it.ID,
			Name:               it.Name,
			Price:              it.Price,
			StartTime:          start,
			EndTime:            end,
			MinParticipants:    int32Of(it.MinParticipants),
			MaxParticipants:    int32Of(it.MaxParticipants),
			AllowMultiple:      it.AllowMultiple,
			SortOrder:          safeIntToInt32(it.SortOrder),
			RegisteredQuantity: safeIntToInt32(it.RegisteredQuantity),
			Remaining:          int32Of(it.Remaining()),
			BelowMinimum:       it.BelowMinimum(),
		})
	}
	return out
}

func toProtoEventDiscounts(ds []*event.Discount) []*v1.EventDiscount {
	out := make([]*v1.EventDiscount, 0, len(ds))
	for _, d := range ds {
		out = append(out, &v1.EventDiscount{MinDistinctItems: safeIntToInt32(d.MinDistinctItems), DiscountAmount: d.DiscountAmount})
	}
	return out
}
