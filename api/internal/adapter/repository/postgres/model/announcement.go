package model

import (
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/announcement"
)

// Announcement is a row of announcements.
type Announcement struct {
	ID        string `gorm:"primaryKey"`
	Title     string
	Body      string
	Pinned    bool
	StartsAt  time.Time
	EndsAt    *time.Time
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Announcement) TableName() string { return "announcements" }

func FromDomainAnnouncement(a *announcement.Announcement) *Announcement {
	return &Announcement{
		ID: a.ID, Title: a.Title, Body: a.Body, Pinned: a.Pinned, StartsAt: a.StartsAt, EndsAt: a.EndsAt,
		CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func (m *Announcement) ToDomain() *announcement.Announcement {
	return &announcement.Announcement{
		ID: m.ID, Title: m.Title, Body: m.Body, Pinned: m.Pinned, StartsAt: m.StartsAt, EndsAt: m.EndsAt,
		CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
