package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// What a chat service shows for the link of a group buy or an event (PV-01
// to PV-06). Whether a guest can read it is asked of GetGroupBuy and
// GetEvent.

const (
	previewNoTitle    = "BuyGo"
	previewDateLayout = "2006/01/02" // as the pages' formatDate
	// The brand picture, served by the site itself (PV-06).
	previewCardPath   = "/social-card.png"
	previewCardWidth  = 1200
	previewCardHeight = 630
)

// Preview is what the tags of one page say. Its texts are each on one line
// and not escaped.
type Preview struct {
	Title, Line         string
	ImageURL, ImageType string
	Width, Height       int
	// PageURL is set by the service to the address of the group buy's or
	// event's own page; the handler appends /p/<product> for a product link.
	PageURL string
}

// PreviewCopies tells the size of the JPEG copy of a cover.
type PreviewCopies interface {
	// CopySize answers ok false when no copy of the file is recorded.
	CopySize(ctx context.Context, fileID string) (width, height int, ok bool, err error)
}

// PreviewService gives the previews of group buys and events.
type PreviewService struct {
	groupBuys  *GroupBuyService
	events     *EventService
	copies     PreviewCopies
	images     image.PublicBase
	siteOrigin string
	zone       *time.Location // of a group buy's deadline
}

// NewPreviewService builds it. defaultZone is the site's default time zone;
// a name the machine does not know means event.FallbackTimeZone.
func NewPreviewService(groupBuys *GroupBuyService, events *EventService, copies PreviewCopies,
	images image.PublicBase, siteOrigin, defaultZone string,
) *PreviewService {
	return &PreviewService{
		groupBuys: groupBuys, events: events, copies: copies, images: images, siteOrigin: siteOrigin,
		zone: zoneOr(defaultZone, zoneOr(event.FallbackTimeZone, time.UTC)),
	}
}

func zoneOr(name string, fallback *time.Location) *time.Location {
	if name == "" {
		return fallback
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return fallback
	}
	return zone
}

// hidden reports whether err says that a guest cannot read the thing.
func hidden(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnauthorized)
}

// GroupBuy is the preview of a group buy, nil when a guest cannot read it.
// ctx carries no caller.
func (s *PreviewService) GroupBuy(ctx context.Context, id string) (*Preview, error) {
	v, err := s.groupBuys.GetGroupBuy(ctx, id)
	if hidden(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	gb := v.GroupBuy
	var parts []string
	if gb.Creator != nil {
		parts = append(parts, oneLine(gb.Creator.DisplayName))
	}
	if gb.Deadline != nil {
		parts = append(parts, gb.Deadline.In(s.zone).Format(previewDateLayout)+" 截止")
	}
	return s.preview(ctx, "/g/"+id, gb.Title, parts, gb.CoverImageKey)
}

// Event is the preview of an event, nil when a guest cannot read it. ctx
// carries no caller.
func (s *PreviewService) Event(ctx context.Context, id string) (*Preview, error) {
	v, err := s.events.GetEvent(ctx, id)
	if hidden(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ev := v.Event
	zone := zoneOr(ev.TimeZone, s.zone)
	date := ev.StartTime.In(zone).Format(previewDateLayout)
	if end := ev.EndTime.In(zone).Format(previewDateLayout); end != date {
		date += "–" + end
	}
	return s.preview(ctx, "/e/"+id, ev.Title, []string{date, oneLine(ev.Location)}, ev.CoverImageKey)
}

// preview puts the address of path, the title, the parts of the line that are not empty and the
// picture together: the cover's JPEG copy when it is recorded and has a
// public address, else the brand picture.
func (s *PreviewService) preview(ctx context.Context, path, title string, parts []string, cover string) (*Preview, error) {
	p := &Preview{
		Title:     oneLine(title),
		ImageURL:  s.siteOrigin + previewCardPath,
		ImageType: "image/png",
		Width:     previewCardWidth,
		Height:    previewCardHeight,
		PageURL:   s.siteOrigin + path,
	}
	if p.Title == "" {
		p.Title = previewNoTitle
	}
	kept := parts[:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	p.Line = strings.Join(kept, " · ")

	copyKey := image.CopyKey(cover)
	if copyKey == "" {
		return p, nil
	}
	url := s.images.URL(copyKey, "")
	if url == "" {
		return p, nil
	}
	width, height, ok, err := s.copies.CopySize(ctx, image.FileID(cover))
	if err != nil {
		return nil, err
	}
	if ok {
		p.ImageURL, p.ImageType, p.Width, p.Height = url, image.ContentTypeOf(copyKey), width, height
	}
	return p, nil
}
