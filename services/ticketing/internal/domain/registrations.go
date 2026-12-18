package domain

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// RegistrationStatus represents the lifecycle state of an attendee's registration.
type RegistrationStatus string

const (
	RegSubmitted      RegistrationStatus = "submitted"
	RegConfirmed      RegistrationStatus = "confirmed"
	RegRejected       RegistrationStatus = "rejected"
	RegWaitlisted     RegistrationStatus = "waitlisted"
	RegCancelled      RegistrationStatus = "cancelled"
	RegPendingPayment RegistrationStatus = "pending_payment"
)

// TicketStatus represents the lifecycle state of an issued ticket.
type TicketStatus string

const (
	TicketValid     TicketStatus = "valid"
	TicketUsed      TicketStatus = "used"
	TicketCancelled TicketStatus = "cancelled"
)

// DecisionAction defines organizer bulk-decision actions on submitted or waitlisted registrations.
type DecisionAction string

const (
	DecisionApprove  DecisionAction = "approve"
	DecisionReject   DecisionAction = "reject"
	DecisionWaitlist DecisionAction = "waitlist"
)

// Registration represents an attendee registration for an event ticket tier.
type Registration struct {
	ID             string
	EventID        string
	TicketTypeID   string
	TicketTypeName string
	EventTitle     string
	EventSlug      string
	EventStartsAt  time.Time
	UserID         string
	HolderName     string
	Status         RegistrationStatus
	TicketID       *string
	DecidedBy      *string
	DecidedAt      *time.Time
	CancelledAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// RegistrationAnswer stores one normalized answer submitted for an event registration question.
type RegistrationAnswer struct {
	RegistrationID string
	QuestionID     string
	Value          string
	CreatedAt      time.Time
}

// AnswerInput represents one caller-submitted question answer before validation.
type AnswerInput struct {
	QuestionID string
	Value      string
}

// Ticket represents an issued free or paid ticket owned by an attendee.
type Ticket struct {
	ID              string
	RegistrationID  string
	EventID         string
	TicketTypeID    string
	TicketTypeName  string
	EventTitle      string
	EventSlug       string
	EventStartsAt   time.Time
	EventEndsAt     time.Time
	EventTimezone   string
	UserID          string
	HolderName      string
	Status          TicketStatus
	QRKeyID         string
	QRToken         string
	CheckedInAt     *time.Time
	CheckedInBy     *string
	CheckinDeviceID *string
	IssuedAt        time.Time
	CancelledAt     *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// RegistrationDetails bundles a registration with its custom answers and optional issued ticket.
type RegistrationDetails struct {
	Registration Registration
	Answers      []RegistrationAnswer
	Ticket       *Ticket
}

// ExportRegistrationRow holds one flattened registration record for organizer CSV export.
type ExportRegistrationRow struct {
	RegistrationID string
	EventID        string
	TicketTypeID   string
	TicketTypeName string
	UserID         string
	HolderName     string
	Status         RegistrationStatus
	TicketID       *string
	TicketStatus   *TicketStatus
	CheckedInAt    *time.Time
	DecidedAt      *time.Time
	CancelledAt    *time.Time
	CreatedAt      time.Time
}

// ParseRegistrationStatus validates a registration status query filter.
func ParseRegistrationStatus(raw string) (RegistrationStatus, error) {
	switch RegistrationStatus(strings.TrimSpace(raw)) {
	case RegSubmitted, RegConfirmed, RegRejected, RegWaitlisted, RegCancelled, RegPendingPayment:
		return RegistrationStatus(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("%w: invalid registration status %q", ErrValidation, raw)
	}
}

// ParseDecisionAction validates an organizer bulk-decision action.
func ParseDecisionAction(raw string) (DecisionAction, error) {
	switch DecisionAction(strings.TrimSpace(raw)) {
	case DecisionApprove, DecisionReject, DecisionWaitlist:
		return DecisionAction(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("%w: decision action must be approve, reject, or waitlist", ErrValidation)
	}
}

// CanDecideRegistration returns the target registration status for an organizer decision,
// or ConflictError when the registration cannot transition under the requested action.
func CanDecideRegistration(cur RegistrationStatus, action DecisionAction) (RegistrationStatus, error) {
	switch cur {
	case RegSubmitted:
		switch action {
		case DecisionApprove:
			return RegConfirmed, nil
		case DecisionReject:
			return RegRejected, nil
		case DecisionWaitlist:
			return RegWaitlisted, nil
		}
	case RegWaitlisted:
		switch action {
		case DecisionApprove:
			return RegConfirmed, nil
		case DecisionReject:
			return RegRejected, nil
		case DecisionWaitlist:
			return "", &ConflictError{
				Code:    "invalid_state",
				Message: "registration is already waitlisted",
			}
		}
	}
	return "", &ConflictError{
		Code:    "invalid_state",
		Message: fmt.Sprintf("cannot %s registration in status %s", action, cur),
	}
}

// NormalizeHolderName resolves and bounds the ticket/registration holder display name.
func NormalizeHolderName(override *string, profileName, tokenName string) (string, error) {
	var raw string
	switch {
	case override != nil && strings.TrimSpace(*override) != "":
		raw = *override
	case strings.TrimSpace(profileName) != "":
		raw = profileName
	case strings.TrimSpace(tokenName) != "":
		raw = tokenName
	default:
		raw = "Attendee"
	}

	cleaned := strings.TrimSpace(raw)
	if utf8.RuneCountInString(cleaned) > 120 {
		return "", fmt.Errorf("%w: holder_name cannot exceed 120 characters", ErrValidation)
	}
	if cleaned == "" {
		return "Attendee", nil
	}
	return cleaned, nil
}

// ValidateRegistrationAnswers validates submitted answers against the event's question definitions.
func ValidateRegistrationAnswers(questions []RegistrationQuestion, inputs []AnswerInput, now time.Time) ([]RegistrationAnswer, error) {
	byQuestion := make(map[string]RegistrationQuestion, len(questions))
	for _, q := range questions {
		byQuestion[q.ID] = q
	}

	seen := make(map[string]struct{}, len(inputs))
	normalizedByQ := make(map[string]string, len(inputs))

	for _, in := range inputs {
		if _, dup := seen[in.QuestionID]; dup {
			return nil, fmt.Errorf("%w: duplicate answer for question %s", ErrValidation, in.QuestionID)
		}
		seen[in.QuestionID] = struct{}{}

		q, ok := byQuestion[in.QuestionID]
		if !ok {
			return nil, fmt.Errorf("%w: unknown registration question %s", ErrValidation, in.QuestionID)
		}

		val, provided, err := normalizeAnswerValue(q, in.Value)
		if err != nil {
			return nil, err
		}
		if provided {
			normalizedByQ[q.ID] = val
		}
	}

	out := make([]RegistrationAnswer, 0, len(normalizedByQ))
	for _, q := range questions {
		val, ok := normalizedByQ[q.ID]
		if !ok || strings.TrimSpace(val) == "" {
			if q.Required {
				return nil, fmt.Errorf("%w: question %q is required", ErrValidation, q.Label)
			}
			continue
		}
		out = append(out, RegistrationAnswer{
			QuestionID: q.ID,
			Value:      val,
			CreatedAt:  now.UTC(),
		})
	}
	return out, nil
}

func normalizeAnswerValue(q RegistrationQuestion, raw string) (string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, nil
	}

	switch q.QuestionType {
	case QuestionShortText:
		if utf8.RuneCountInString(trimmed) > 300 {
			return "", false, fmt.Errorf("%w: answer for %q cannot exceed 300 characters", ErrValidation, q.Label)
		}
		return trimmed, true, nil

	case QuestionLongText:
		if utf8.RuneCountInString(trimmed) > 4000 {
			return "", false, fmt.Errorf("%w: answer for %q cannot exceed 4000 characters", ErrValidation, q.Label)
		}
		return trimmed, true, nil

	case QuestionNumber:
		f, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", false, fmt.Errorf("%w: answer for %q must be a valid number", ErrValidation, q.Label)
		}
		return trimmed, true, nil

	case QuestionSingleChoice:
		for _, opt := range q.Options {
			if opt == trimmed {
				return opt, true, nil
			}
		}
		return "", false, fmt.Errorf("%w: answer for %q must match one of the configured options", ErrValidation, q.Label)

	case QuestionMultipleChoice:
		choices, err := parseMultiChoice(trimmed)
		if err != nil {
			return "", false, fmt.Errorf("%w: answer for %q must be a JSON string array or comma-separated list of options", ErrValidation, q.Label)
		}
		if len(choices) == 0 {
			return "", false, nil
		}
		allowed := make(map[string]struct{}, len(q.Options))
		for _, opt := range q.Options {
			allowed[opt] = struct{}{}
		}
		pickedSeen := make(map[string]struct{}, len(choices))
		cleanChoices := make([]string, 0, len(choices))
		for _, ch := range choices {
			if _, ok := allowed[ch]; !ok {
				return "", false, fmt.Errorf("%w: choice %q for %q is not a valid option", ErrValidation, ch, q.Label)
			}
			if _, dup := pickedSeen[ch]; dup {
				continue
			}
			pickedSeen[ch] = struct{}{}
			cleanChoices = append(cleanChoices, ch)
		}
		encoded, err := json.Marshal(cleanChoices)
		if err != nil {
			return "", false, err
		}
		return string(encoded), true, nil

	default:
		return "", false, fmt.Errorf("%w: unsupported question type %q", ErrValidation, q.QuestionType)
	}
}

func parseMultiChoice(trimmed string) ([]string, error) {
	if strings.HasPrefix(trimmed, "[") {
		var arr []string
		if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
			return nil, err
		}
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if clean := strings.TrimSpace(s); clean != "" {
				out = append(out, clean)
			}
		}
		return out, nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if clean := strings.TrimSpace(part); clean != "" {
			out = append(out, clean)
		}
	}
	return out, nil
}

// SanitizeCSVCell neutralizes spreadsheet formula injection by prefixing values
// starting with formula trigger characters (=, +, -, @, tab, CR) with a single quote.
func SanitizeCSVCell(raw string) string {
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "\t") || strings.HasPrefix(raw, "\r") {
		return "'" + raw
	}
	trimmed := strings.TrimLeft(raw, " \t\r\n")
	if trimmed == "" {
		return raw
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + raw
	default:
		return raw
	}
}
