package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/domain"
)

func TestEventStateMachineAndDeleteGuard(t *testing.T) {
	allStatuses := []domain.EventStatus{
		domain.EventDraft,
		domain.EventPublished,
		domain.EventClosed,
		domain.EventCompleted,
		domain.EventCancelled,
	}
	legal := map[[2]domain.EventStatus]bool{
		{domain.EventDraft, domain.EventPublished}:     true,
		{domain.EventPublished, domain.EventClosed}:    true,
		{domain.EventPublished, domain.EventCancelled}: true,
		{domain.EventClosed, domain.EventCompleted}:    true,
		{domain.EventClosed, domain.EventCancelled}:    true,
	}

	for _, from := range allStatuses {
		for _, to := range allStatuses {
			want := legal[[2]domain.EventStatus{from, to}]
			require.Equal(t, want, domain.CanTransitionEvent(from, to), "transition %s -> %s", from, to)
		}
	}

	require.True(t, domain.CanDeleteEvent(domain.EventDraft, false))
	require.False(t, domain.CanDeleteEvent(domain.EventDraft, true), "admin-unpublished drafts stay non-deletable")
	require.False(t, domain.CanDeleteEvent(domain.EventPublished, true))
	require.False(t, domain.CanDeleteEvent(domain.EventClosed, true))
	require.False(t, domain.CanDeleteEvent(domain.EventCompleted, true))
	require.False(t, domain.CanDeleteEvent(domain.EventCancelled, true))

	require.False(t, domain.EventPubliclyVisible(domain.EventDraft))
	require.True(t, domain.EventPubliclyVisible(domain.EventPublished))
	require.True(t, domain.EventPubliclyVisible(domain.EventClosed))
	require.True(t, domain.EventPubliclyVisible(domain.EventCompleted))
	require.True(t, domain.EventPubliclyVisible(domain.EventCancelled))
}

func TestEventValidationHelpersAndICS(t *testing.T) {
	tz, err := domain.NormalizeEventTimezone("")
	require.NoError(t, err)
	require.Equal(t, "Africa/Addis_Ababa", tz)

	_, err = domain.NormalizeEventTimezone("Not/A_Zone")
	require.ErrorIs(t, err, domain.ErrValidation)

	now := time.Date(2027, 1, 10, 6, 0, 0, 0, time.UTC)
	require.NoError(t, domain.ValidateEventTimes(now, now.Add(time.Hour)))
	require.ErrorIs(t, domain.ValidateEventTimes(now, now.Add(-time.Minute)), domain.ErrValidation)

	ext, err := domain.ValidateUploadSpec("image/webp", 1024)
	require.NoError(t, err)
	require.Equal(t, ".webp", ext)
	_, err = domain.ValidateUploadSpec("application/pdf", 1024)
	require.ErrorIs(t, err, domain.ErrValidation)
	_, err = domain.ValidateUploadSpec("image/png", domain.MaxUploadBytes+1)
	require.ErrorIs(t, err, domain.ErrValidation)

	_, err = domain.NormalizeCoverImage(&domain.CoverImage{
		Thumb: "javascript:alert(1)",
		Card:  "https://cdn.example.com/c.png",
		Full:  "https://cdn.example.com/f.png",
	})
	require.ErrorIs(t, err, domain.ErrValidation)

	cover, err := domain.NormalizeCoverImage(&domain.CoverImage{
		Thumb: "/v1/uploads/local/img.png",
		Card:  "/v1/uploads/local/img.png",
		Full:  "https://cdn.example.com/f.png",
	})
	require.NoError(t, err)
	require.Equal(t, "/v1/uploads/local/img.png", cover.Thumb)

	venue := "Main Hall, Building 5"
	ics := domain.FormatEventICS(domain.EventDetails{
		Event: domain.Event{
			ID:        "evt-1",
			Title:     "Go, Systems; Workshop",
			City:      "Adama",
			Format:    domain.FormatHybrid,
			VenueName: &venue,
			StartsAt:  now,
			EndsAt:    now.Add(2 * time.Hour),
			Status:    domain.EventPublished,
		},
	}, "http://localhost:3000/events/go-systems", now)
	require.Contains(t, ics, "SUMMARY:Go\\, Systems\\; Workshop\r\n")
	require.Contains(t, ics, "LOCATION:Main Hall\\, Building 5\\, Adama\r\n")
	require.Contains(t, ics, "STATUS:CONFIRMED\r\n")
}
