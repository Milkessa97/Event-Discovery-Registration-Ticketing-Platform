package domain

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// EventStatus represents the lifecycle state of an event (P1-build-guide & API-CONTRACT-DRAFT §2).
type EventStatus string

const (
	EventDraft     EventStatus = "draft"
	EventPublished EventStatus = "published"
	EventClosed    EventStatus = "closed"
	EventCompleted EventStatus = "completed"
	EventCancelled EventStatus = "cancelled"
)

// EventFormat describes how attendees participate in an event.
type EventFormat string

const (
	FormatInPerson EventFormat = "in_person"
	FormatOnline   EventFormat = "online"
	FormatHybrid   EventFormat = "hybrid"
)

// MaxUploadBytes bounds cover image uploads to 5 MiB.
const MaxUploadBytes int64 = 5 * 1024 * 1024

// CoverImage stores thumbnail, card, and full variant URLs produced after image upload.
type CoverImage struct {
	Thumb string `json:"thumb"`
	Card  string `json:"card"`
	Full  string `json:"full"`
}

// PriceSummary summarizes pricing for EventSummary without breaking P2 minor-unit money rules.
type PriceSummary struct {
	IsFree   bool
	From     *int64
	Currency *string
}

// Category classifies an event for discovery and filtering.
type Category struct {
	ID        string
	Slug      string
	Name      string
	CreatedAt time.Time
}

// Tag provides secondary topical labels for events.
type Tag struct {
	ID        string
	Slug      string
	Name      string
	CreatedAt time.Time
}

// EventSummary is the lightweight projection embedded in lists and OrganizationPageResponse.
type EventSummary struct {
	ID           string
	Slug         string
	Title        string
	Status       EventStatus
	StartsAt     time.Time
	EndsAt       time.Time
	Timezone     string
	City         string
	Format       EventFormat
	CoverImage   *CoverImage
	PriceSummary PriceSummary
	Organization Organization
}

// Event stores full event entity state matching core.events.
type Event struct {
	ID                   string
	OrganizationID       string
	Slug                 string
	Title                string
	Description          string
	CategoryID           *string
	Status               EventStatus
	EverPublished        bool
	PublishedAt          *time.Time
	UnpublishedByAdminAt *time.Time
	StartsAt             time.Time
	EndsAt               time.Time
	Timezone             string
	City                 string
	Format               EventFormat
	VenueName            *string
	VenueAddress         *string
	OnlineURL            *string
	CoverImage           *CoverImage
	CreatedBy            string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// EventDetails bundles full event state with resolved organization, category, and tags.
type EventDetails struct {
	Event        Event
	Organization Organization
	Category     *Category
	Tags         []Tag
	PriceSummary PriceSummary
}

// AdminEventItem pairs EventSummary with moderation metadata for GET /v1/admin/events.
type AdminEventItem struct {
	Event                EventSummary
	EverPublished        bool
	PublishedAt          *time.Time
	UnpublishedByAdminAt *time.Time
	CreatedAt            time.Time
}

// CanTransitionEvent enforces core's explicit event lifecycle state machine:
// draft -> published -> closed -> completed, plus {published, closed} -> cancelled.
// Admin takedown uses a separate moderation action preserving ever_published = true.
func CanTransitionEvent(from, to EventStatus) bool {
	switch from {
	case EventDraft:
		return to == EventPublished
	case EventPublished:
		return to == EventClosed || to == EventCancelled
	case EventClosed:
		return to == EventCompleted || to == EventCancelled
	default:
		return false
	}
}

// CanDeleteEvent enforces draft-only deletion: once ever published, an event must be cancelled instead.
func CanDeleteEvent(status EventStatus, everPublished bool) bool {
	return status == EventDraft && !everPublished
}

// EventPubliclyVisible reports whether non-members may view an event page or .ics feed.
func EventPubliclyVisible(status EventStatus) bool {
	return status != EventDraft
}

// ParseEventStatus parses and validates an EventStatus value.
func ParseEventStatus(raw string) (EventStatus, error) {
	switch EventStatus(strings.TrimSpace(raw)) {
	case EventDraft:
		return EventDraft, nil
	case EventPublished:
		return EventPublished, nil
	case EventClosed:
		return EventClosed, nil
	case EventCompleted:
		return EventCompleted, nil
	case EventCancelled:
		return EventCancelled, nil
	default:
		return "", fmt.Errorf("%w: invalid event status", ErrValidation)
	}
}

// ParseEventFormat parses and validates an EventFormat value.
func ParseEventFormat(raw string) (EventFormat, error) {
	switch EventFormat(strings.TrimSpace(raw)) {
	case FormatInPerson:
		return FormatInPerson, nil
	case FormatOnline:
		return FormatOnline, nil
	case FormatHybrid:
		return FormatHybrid, nil
	default:
		return "", fmt.Errorf("%w: event format must be in_person, online, or hybrid", ErrValidation)
	}
}

// NormalizeEventTitle validates and trims event titles.
func NormalizeEventTitle(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(trimmed)
	if n == 0 || n > 160 {
		return "", fmt.Errorf("%w: title must be between 1 and 160 characters", ErrValidation)
	}
	return trimmed, nil
}

// NormalizeEventDescription trims and bounds event descriptions.
func NormalizeEventDescription(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) > 10000 {
		return "", fmt.Errorf("%w: description cannot exceed 10000 characters", ErrValidation)
	}
	return trimmed, nil
}

// NormalizeEventCity trims and bounds event city names.
func NormalizeEventCity(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) > 120 {
		return "", fmt.Errorf("%w: city cannot exceed 120 characters", ErrValidation)
	}
	return trimmed, nil
}

// NormalizeEventTimezone defaults empty timezone to Africa/Addis_Ababa and validates against IANA tzdata.
func NormalizeEventTimezone(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "Africa/Addis_Ababa", nil
	}
	if _, err := time.LoadLocation(trimmed); err != nil {
		return "", fmt.Errorf("%w: invalid IANA timezone", ErrValidation)
	}
	return trimmed, nil
}

// ValidateEventTimes checks start/end ordering matching ck_events_time_order.
func ValidateEventTimes(startsAt, endsAt time.Time) error {
	if startsAt.IsZero() || endsAt.IsZero() {
		return fmt.Errorf("%w: starts_at and ends_at are required", ErrValidation)
	}
	if endsAt.Before(startsAt) {
		return fmt.Errorf("%w: ends_at must be greater than or equal to starts_at", ErrValidation)
	}
	return nil
}

// NormalizeEventLocation validates venue metadata and online join URL bounds.
func NormalizeEventLocation(venueName, venueAddr, onlineURL *string) (*string, *string, *string, error) {
	vn := normalizeOptionalText(venueName, 160)
	va := normalizeOptionalText(venueAddr, 300)
	var cleanVenueName, cleanVenueAddr *string
	if venueName != nil {
		if utf8.RuneCountInString(strings.TrimSpace(*venueName)) > 160 {
			return nil, nil, nil, fmt.Errorf("%w: venue_name cannot exceed 160 characters", ErrValidation)
		}
		cleanVenueName = vn
	}
	if venueAddr != nil {
		if utf8.RuneCountInString(strings.TrimSpace(*venueAddr)) > 300 {
			return nil, nil, nil, fmt.Errorf("%w: venue_address cannot exceed 300 characters", ErrValidation)
		}
		cleanVenueAddr = va
	}
	cleanURL, err := NormalizeOptionalHTTPURL(onlineURL, "online_url")
	if err != nil {
		return nil, nil, nil, err
	}
	return cleanVenueName, cleanVenueAddr, cleanURL, nil
}

func normalizeOptionalText(raw *string, maxLen int) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > maxLen {
		return nil
	}
	return &trimmed
}

// NormalizeCoverImage validates thumb, card, and full cover image URLs.
func NormalizeCoverImage(img *CoverImage) (*CoverImage, error) {
	if img == nil {
		return nil, nil
	}
	t, err := normalizeImageURL(img.Thumb, "cover_image.thumb")
	if err != nil {
		return nil, err
	}
	c, err := normalizeImageURL(img.Card, "cover_image.card")
	if err != nil {
		return nil, err
	}
	f, err := normalizeImageURL(img.Full, "cover_image.full")
	if err != nil {
		return nil, err
	}
	return &CoverImage{Thumb: t, Card: c, Full: f}, nil
}

func normalizeImageURL(raw, field string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 512 {
		return "", fmt.Errorf("%w: %s must be a non-empty URL up to 512 characters", ErrValidation, field)
	}
	// Allow local dev relative paths (/v1/uploads/local/...) alongside http(s) URLs.
	if strings.HasPrefix(trimmed, "/v1/uploads/local/") && !strings.Contains(trimmed, "..") {
		return trimmed, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%w: %s must use http(s) or a valid upload path", ErrValidation, field)
	}
	return trimmed, nil
}

// NormalizeTagInputs converts up to 10 caller tag labels into unique canonical {slug, name} pairs.
func NormalizeTagInputs(raw []string) ([]Tag, error) {
	if len(raw) > 10 {
		return nil, fmt.Errorf("%w: at most 10 tags are allowed per event", ErrValidation)
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]Tag, 0, len(raw))
	for _, item := range raw {
		label := strings.TrimSpace(item)
		if label == "" {
			continue
		}
		if utf8.RuneCountInString(label) > 40 {
			return nil, fmt.Errorf("%w: tag length cannot exceed 40 characters", ErrValidation)
		}
		slug := Slugify(label)
		if len(slug) < 2 {
			return nil, fmt.Errorf("%w: tag %q must contain at least 2 alphanumeric characters", ErrValidation, item)
		}
		if _, dup := seen[slug]; dup {
			continue
		}
		seen[slug] = struct{}{}
		out = append(out, Tag{Slug: slug, Name: label})
	}
	return out, nil
}

// ValidateUploadSpec validates upload MIME type and byte size before issuing a presigned URL.
func ValidateUploadSpec(contentType string, contentLength int64) (string, error) {
	if contentLength <= 0 || contentLength > MaxUploadBytes {
		return "", fmt.Errorf("%w: content_length must be between 1 and %d bytes", ErrValidation, MaxUploadBytes)
	}
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "image/jpeg":
		return ".jpg", nil
	case "image/png":
		return ".png", nil
	case "image/webp":
		return ".webp", nil
	default:
		return "", fmt.Errorf("%w: content_type must be image/jpeg, image/png, or image/webp", ErrValidation)
	}
}

// FormatEventICS renders an RFC 5545 iCalendar document for calendar downloads (EVT-13).
// Callers must redact online_url prior to passing ev if the viewer is not authorized to see it.
func FormatEventICS(ev EventDetails, eventURL string, now time.Time) string {
	locParts := make([]string, 0, 2)
	if ev.Event.VenueName != nil && *ev.Event.VenueName != "" {
		locParts = append(locParts, *ev.Event.VenueName)
	}
	if ev.Event.VenueAddress != nil && *ev.Event.VenueAddress != "" {
		locParts = append(locParts, *ev.Event.VenueAddress)
	} else if ev.Event.City != "" {
		locParts = append(locParts, ev.Event.City)
	}
	location := strings.Join(locParts, ", ")
	if location == "" && ev.Event.Format == FormatOnline {
		location = "Online"
	}

	desc := ev.Event.Description
	if ev.Event.OnlineURL != nil && *ev.Event.OnlineURL != "" {
		if desc != "" {
			desc += "\n\nJoin link: " + *ev.Event.OnlineURL
		} else {
			desc = "Join link: " + *ev.Event.OnlineURL
		}
	}

	var b strings.Builder
	writeLine := func(k, v string) {
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(v)
		b.WriteString("\r\n")
	}

	writeLine("BEGIN", "VCALENDAR")
	writeLine("VERSION", "2.0")
	writeLine("PRODID", "-//Event Platform//Events//EN")
	writeLine("CALSCALE", "GREGORIAN")
	writeLine("METHOD", "PUBLISH")
	writeLine("BEGIN", "VEVENT")
	writeLine("UID", ev.Event.ID+"@events.local")
	writeLine("DTSTAMP", now.UTC().Format("20060102T150405Z"))
	writeLine("DTSTART", ev.Event.StartsAt.UTC().Format("20060102T150405Z"))
	writeLine("DTEND", ev.Event.EndsAt.UTC().Format("20060102T150405Z"))
	writeLine("SUMMARY", escapeICSText(ev.Event.Title))
	if desc != "" {
		writeLine("DESCRIPTION", escapeICSText(desc))
	}
	if location != "" {
		writeLine("LOCATION", escapeICSText(location))
	}
	if eventURL != "" {
		writeLine("URL", eventURL)
	}
	status := "CONFIRMED"
	if ev.Event.Status == EventCancelled {
		status = "CANCELLED"
	}
	writeLine("STATUS", status)
	writeLine("END", "VEVENT")
	writeLine("END", "VCALENDAR")
	return b.String()
}

func escapeICSText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\r\n", `\n`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, ",", `\,`)
	s = strings.ReplaceAll(s, ";", `\;`)
	return s
}
