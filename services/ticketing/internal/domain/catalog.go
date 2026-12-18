// Package domain holds ticketing business rules, state validation, and invariants with zero framework imports.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Canonical domain sentinel errors mapped cleanly to ProblemError HTTP status codes.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrValidation   = errors.New("validation error")
)

// ConflictError attaches a machine-readable conflict type code (for example sold_out, ticket_type_in_use).
type ConflictError struct {
	Code    string
	Message string
}

func (e *ConflictError) Error() string {
	return ErrConflict.Error() + ": " + e.Message
}

func (e *ConflictError) Unwrap() error {
	return ErrConflict
}

// RateLimitError indicates a per-user or per-route throttle has been exceeded.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return "rate limit exceeded"
}

// OrgRole matches core's organization_members roles stored in organization_members_rm.
type OrgRole string

const (
	RoleOwner   OrgRole = "owner"
	RoleStaff   OrgRole = "staff"
	RoleCheckin OrgRole = "checkin"
)

// HasMinRole enforces role hierarchy owner > staff > checkin.
func HasMinRole(actual, required OrgRole) bool {
	return roleRank(actual) > 0 && roleRank(actual) >= roleRank(required)
}

func roleRank(r OrgRole) int {
	switch r {
	case RoleOwner:
		return 3
	case RoleStaff:
		return 2
	case RoleCheckin:
		return 1
	default:
		return 0
	}
}

// EventStatus mirrors core's event lifecycle status stored in events_rm.
type EventStatus string

const (
	EventDraft     EventStatus = "draft"
	EventPublished EventStatus = "published"
	EventClosed    EventStatus = "closed"
	EventCompleted EventStatus = "completed"
	EventCancelled EventStatus = "cancelled"
)

// AvailabilityBucket exposes coarse capacity status publicly without leaking exact seat counts.
type AvailabilityBucket string

const (
	AvailabilityAvailable AvailabilityBucket = "available"
	AvailabilityFewLeft   AvailabilityBucket = "few_left"
	AvailabilitySoldOut   AvailabilityBucket = "sold_out"
)

// RegistrationMode defines how registrations are processed for an event.
type RegistrationMode string

const (
	ModeOpen        RegistrationMode = "open"
	ModeApproval    RegistrationMode = "approval"
	ModeApplication RegistrationMode = "application"
)

// QuestionType constrains supported custom registration question formats.
type QuestionType string

const (
	QuestionShortText      QuestionType = "short_text"
	QuestionLongText       QuestionType = "long_text"
	QuestionSingleChoice   QuestionType = "single_choice"
	QuestionMultipleChoice QuestionType = "multiple_choice"
	QuestionNumber         QuestionType = "number"
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// Money represents currency-aware monetary amounts using minor units only (never floats).
type Money struct {
	AmountMinor int64
	Currency    string
}

// OrganizationRM is ticketing's local read model of core.organizations.
type OrganizationRM struct {
	OrganizationID string
	Slug           string
	Name           string
	Verified       bool
	UpdatedAt      time.Time
}

// OrganizationMemberRM is ticketing's local read model of core.organization_members.
type OrganizationMemberRM struct {
	OrganizationID string
	UserID         string
	Role           OrgRole
	UpdatedAt      time.Time
}

// EventRM is ticketing's local read model of core.events.
type EventRM struct {
	EventID        string
	OrganizationID string
	Slug           string
	Title          string
	Status         EventStatus
	StartsAt       time.Time
	EndsAt         time.Time
	Timezone       string
	UpdatedAt      time.Time
}

// UserRM is ticketing's local non-PII user display name read model.
type UserRM struct {
	UserID      string
	DisplayName string
	UpdatedAt   time.Time
}

// TicketType represents a ticket tier and its inventory counters.
type TicketType struct {
	ID          string
	EventID     string
	Name        string
	Description string
	Price       Money
	Capacity    *int32
	SoldCount   int32
	HeldCount   int32
	SalesStart  *time.Time
	SalesEnd    *time.Time
	Position    int32
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// RegistrationSettings configures registration behavior and waitlist policy for an event.
type RegistrationSettings struct {
	EventID         string
	Mode            RegistrationMode
	EventCapacity   *int32
	WaitlistEnabled bool
	UpdatedAt       time.Time
}

// RegistrationQuestion defines an organizer custom question displayed during registration.
type RegistrationQuestion struct {
	ID           string
	EventID      string
	Position     int32
	Label        string
	QuestionType QuestionType
	Required     bool
	Options      []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// QuestionInput carries validated caller fields when replacing an event's question list.
type QuestionInput struct {
	Label        string
	QuestionType string
	Required     bool
	Options      []string
}

// ComputeAvailability maps exact DB capacity/sold/held counts to coarse public buckets.
func ComputeAvailability(capacity *int32, soldCount, heldCount int32) AvailabilityBucket {
	if capacity == nil {
		return AvailabilityAvailable
	}
	remaining := *capacity - soldCount - heldCount
	if remaining <= 0 {
		return AvailabilitySoldOut
	}
	if remaining <= 5 || (*capacity >= 20 && int64(remaining)*10 <= int64(*capacity)) {
		return AvailabilityFewLeft
	}
	return AvailabilityAvailable
}

// NormalizeTicketTypeName validates and trims a ticket tier name.
func NormalizeTicketTypeName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(trimmed)
	if n == 0 || n > 120 {
		return "", fmt.Errorf("%w: ticket type name must be between 1 and 120 characters", ErrValidation)
	}
	return trimmed, nil
}

// NormalizeTicketTypeDescription trims and bounds a ticket tier description.
func NormalizeTicketTypeDescription(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) > 2000 {
		return "", fmt.Errorf("%w: description cannot exceed 2000 characters", ErrValidation)
	}
	return trimmed, nil
}

// ValidateMoney validates non-negative integer minor-unit pricing and 3-letter ISO currency code.
func ValidateMoney(amountMinor int64, rawCurrency string) (Money, error) {
	if amountMinor < 0 {
		return Money{}, fmt.Errorf("%w: price_amount_minor cannot be negative", ErrValidation)
	}
	cur := strings.ToUpper(strings.TrimSpace(rawCurrency))
	if cur == "" {
		cur = "ETB"
	}
	if !currencyRe.MatchString(cur) {
		return Money{}, fmt.Errorf("%w: currency must be a 3-letter uppercase ISO code", ErrValidation)
	}
	return Money{AmountMinor: amountMinor, Currency: cur}, nil
}

// ValidateTicketCapacity validates nullable ticket capacity bounds.
func ValidateTicketCapacity(capPtr *int32) error {
	if capPtr != nil && *capPtr < 0 {
		return fmt.Errorf("%w: capacity cannot be negative", ErrValidation)
	}
	return nil
}

// ValidateSalesWindow checks sales_end_at >= sales_start_at when both bounds are provided.
func ValidateSalesWindow(start, end *time.Time) error {
	if start != nil && end != nil && end.Before(*start) {
		return fmt.Errorf("%w: sales_end_at must be greater than or equal to sales_start_at", ErrValidation)
	}
	return nil
}

// ParseRegistrationMode validates registration mode string.
func ParseRegistrationMode(raw string) (RegistrationMode, error) {
	switch RegistrationMode(strings.TrimSpace(raw)) {
	case ModeOpen:
		return ModeOpen, nil
	case ModeApproval:
		return ModeApproval, nil
	case ModeApplication:
		return ModeApplication, nil
	default:
		return "", fmt.Errorf("%w: mode must be open, approval, or application", ErrValidation)
	}
}

// ValidateQuestions sanitizes and validates the complete ordered question set for an event.
func ValidateQuestions(inputs []QuestionInput) ([]RegistrationQuestion, error) {
	if len(inputs) > 30 {
		return nil, fmt.Errorf("%w: at most 30 registration questions are allowed per event", ErrValidation)
	}
	out := make([]RegistrationQuestion, 0, len(inputs))
	for i, in := range inputs {
		label := strings.TrimSpace(in.Label)
		n := utf8.RuneCountInString(label)
		if n == 0 || n > 200 {
			return nil, fmt.Errorf("%w: question %d label must be between 1 and 200 characters", ErrValidation, i+1)
		}

		qt := QuestionType(strings.TrimSpace(in.QuestionType))
		var cleanOpts []string
		switch qt {
		case QuestionShortText, QuestionLongText, QuestionNumber:
			if len(in.Options) > 0 {
				return nil, fmt.Errorf("%w: question %d of type %s must not define options", ErrValidation, i+1, qt)
			}
		case QuestionSingleChoice, QuestionMultipleChoice:
			seen := make(map[string]struct{}, len(in.Options))
			for _, rawOpt := range in.Options {
				opt := strings.TrimSpace(rawOpt)
				if opt == "" {
					continue
				}
				if utf8.RuneCountInString(opt) > 120 {
					return nil, fmt.Errorf("%w: option length cannot exceed 120 characters", ErrValidation)
				}
				if _, dup := seen[strings.ToLower(opt)]; dup {
					continue
				}
				seen[strings.ToLower(opt)] = struct{}{}
				cleanOpts = append(cleanOpts, opt)
			}
			if len(cleanOpts) < 2 || len(cleanOpts) > 50 {
				return nil, fmt.Errorf("%w: choice question %d requires between 2 and 50 unique options", ErrValidation, i+1)
			}
		default:
			return nil, fmt.Errorf("%w: invalid question_type %q", ErrValidation, in.QuestionType)
		}

		out = append(out, RegistrationQuestion{
			Position:     int32(i),
			Label:        label,
			QuestionType: qt,
			Required:     in.Required,
			Options:      cleanOpts,
		})
	}
	return out, nil
}
