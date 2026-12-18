package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxFutureCheckInSkew rejects offline device scans stamped more than 5 minutes in the future.
	MaxFutureCheckInSkew = 5 * time.Minute
	// MaxPastBeforeIssuedSkew tolerates small device clock drift against ticket issued_at.
	MaxPastBeforeIssuedSkew = 5 * time.Minute
)

// ConflictResolution classifies how an already checked-in ticket conflict was resolved (R7).
type ConflictResolution string

const (
	ResolutionKeptExisting        ConflictResolution = "kept_existing"
	ResolutionReplacedWithEarlier ConflictResolution = "replaced_with_earlier"
	ResolutionDuplicateBatch      ConflictResolution = "duplicate_batch"
)

// QRSigningKey stores public Ed25519 key metadata used by offline scanners to verify ticket QRs.
type QRSigningKey struct {
	KeyID        string
	PublicKeyB64 string
	Algorithm    string
	Active       bool
	CreatedAt    time.Time
	RetiredAt    *time.Time
}

// QRPayload holds the authenticated claims decoded from a verified Ed25519 ticket QR token.
type QRPayload struct {
	Version  int
	TicketID string
	EventID  string
	UserID   string
	KeyID    string
}

// ManifestTicket represents one lightweight ticket record included in an offline check-in manifest.
// Fields and JSON tags stay in alphabetical order without omitempty to match OpenAPI wire JSON cleanly.
type ManifestTicket struct {
	CheckedInAt    *time.Time   `json:"checked_in_at"`
	HolderName     string       `json:"holder_name"`
	ID             string       `json:"id"`
	RegistrationID string       `json:"registration_id"`
	Status         TicketStatus `json:"status"`
	TicketTypeID   string       `json:"ticket_type_id"`
	TicketTypeName string       `json:"ticket_type_name"`
	UpdatedAt      time.Time    `json:"updated_at"`
}

// CheckInManifest represents the signed snapshot downloaded by door scanners before going offline.
type CheckInManifest struct {
	EventID     string
	EventTitle  string
	EventSlug   string
	EventStatus EventStatus
	KeyID       string
	GeneratedAt time.Time
	Tickets     []ManifestTicket
	Signature   string
}

// CheckInConflict represents an append-only audit row recorded during offline scan reconciliation (R7).
type CheckInConflict struct {
	ID              string
	EventID         string
	TicketID        string
	DeviceID        string
	ScannedAt       time.Time
	WinnerScannedAt time.Time
	WinnerDeviceID  *string
	Resolution      ConflictResolution
	RecordedAt      time.Time
}

// OfflineScanInput is one scan item uploaded by an offline scanner batch.
type OfflineScanInput struct {
	QRToken   string
	ScannedAt time.Time
}

// RejectedScan reports an invalid/wrong-event/cancelled scan without aborting valid batch items.
type RejectedScan struct {
	Index    int
	TicketID *string
	Reason   string
}

// BatchCheckInResult summarizes offline check-in batch reconciliation outcomes.
type BatchCheckInResult struct {
	Accepted   int
	Duplicates int
	Rejected   []RejectedScan
	Conflicts  int
}

// NormalizeDeviceID sanitizes a scanner device identifier.
func NormalizeDeviceID(raw *string, fallback string) (string, error) {
	val := fallback
	if raw != nil && strings.TrimSpace(*raw) != "" {
		val = *raw
	}
	cleaned := strings.TrimSpace(val)
	if cleaned == "" {
		cleaned = "web-scanner"
	}
	if utf8.RuneCountInString(cleaned) > 120 {
		return "", fmt.Errorf("%w: device_id cannot exceed 120 characters", ErrValidation)
	}
	return cleaned, nil
}

// CanCheckInEventStatus verifies the event is currently in a state where door check-in is valid.
func CanCheckInEventStatus(st EventStatus) error {
	if st == EventPublished || st == EventClosed {
		return nil
	}
	return &ConflictError{
		Code:    "event_not_checkable",
		Message: fmt.Sprintf("check-in is not allowed while event status is %s", st),
	}
}

// ValidateBatchScanTime ensures an offline device timestamp is neither unrealistically in the future
// nor before the ticket was issued (minus small clock drift allowance).
func ValidateBatchScanTime(scannedAt, issuedAt, now time.Time) (string, bool) {
	s := scannedAt.UTC()
	if s.IsZero() {
		return "missing_scanned_at", false
	}
	if s.After(now.UTC().Add(MaxFutureCheckInSkew)) {
		return "future_scanned_at", false
	}
	if s.Before(issuedAt.UTC().Add(-MaxPastBeforeIssuedSkew)) {
		return "scanned_before_issued", false
	}
	return "", true
}
