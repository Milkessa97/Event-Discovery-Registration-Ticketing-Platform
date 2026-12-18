package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/ticketing/internal/domain"
)

func TestValidateRegistrationAnswersAndSanitizeCSV(t *testing.T) {
	now := time.Now().UTC()
	questions := []domain.RegistrationQuestion{
		{ID: "q-req", Label: "Full Track", QuestionType: domain.QuestionSingleChoice, Required: true, Options: []string{"Go", "Rust"}},
		{ID: "q-num", Label: "Years Exp", QuestionType: domain.QuestionNumber, Required: false},
		{ID: "q-multi", Label: "Skills", QuestionType: domain.QuestionMultipleChoice, Required: false, Options: []string{"SQL", "K8s", "Go"}},
	}

	// Missing required question -> ErrValidation
	_, err := domain.ValidateRegistrationAnswers(questions, nil, now)
	require.ErrorIs(t, err, domain.ErrValidation)

	// Invalid option -> ErrValidation
	_, err = domain.ValidateRegistrationAnswers(questions, []domain.AnswerInput{
		{QuestionID: "q-req", Value: "Python"},
	}, now)
	require.ErrorIs(t, err, domain.ErrValidation)

	// Unknown question ID -> ErrValidation
	_, err = domain.ValidateRegistrationAnswers(questions, []domain.AnswerInput{
		{QuestionID: "q-req", Value: "Go"},
		{QuestionID: "q-unknown", Value: "x"},
	}, now)
	require.ErrorIs(t, err, domain.ErrValidation)

	// Non-numeric answer for number -> ErrValidation
	_, err = domain.ValidateRegistrationAnswers(questions, []domain.AnswerInput{
		{QuestionID: "q-req", Value: "Go"},
		{QuestionID: "q-num", Value: "five"},
	}, now)
	require.ErrorIs(t, err, domain.ErrValidation)

	// Valid multi-choice (comma-separated and deduplicated)
	out, err := domain.ValidateRegistrationAnswers(questions, []domain.AnswerInput{
		{QuestionID: "q-req", Value: "Go"},
		{QuestionID: "q-num", Value: "3.5"},
		{QuestionID: "q-multi", Value: "SQL, Go, SQL"},
	}, now)
	require.NoError(t, err)
	require.Len(t, out, 3)
	require.Equal(t, `["SQL","Go"]`, out[2].Value)

	// CSV formula neutralization
	require.Equal(t, "'=cmd|' /C calc'!A0", domain.SanitizeCSVCell("=cmd|' /C calc'!A0"))
	require.Equal(t, "'+1+1", domain.SanitizeCSVCell("+1+1"))
	require.Equal(t, "'-10", domain.SanitizeCSVCell("-10"))
	require.Equal(t, "'@SUM(1+1)", domain.SanitizeCSVCell("@SUM(1+1)"))
	require.Equal(t, "'  =HYPERLINK()", domain.SanitizeCSVCell("  =HYPERLINK()"))
	require.Equal(t, "'\t=1", domain.SanitizeCSVCell("\t=1"))
	require.Equal(t, "'\r+1", domain.SanitizeCSVCell("\r+1"))
	require.Equal(t, "Abebe Kebede", domain.SanitizeCSVCell("Abebe Kebede"))

	// Decision transitions
	next, err := domain.CanDecideRegistration(domain.RegSubmitted, domain.DecisionApprove)
	require.NoError(t, err)
	require.Equal(t, domain.RegConfirmed, next)
	_, err = domain.CanDecideRegistration(domain.RegWaitlisted, domain.DecisionWaitlist)
	require.ErrorIs(t, err, domain.ErrConflict)
	_, err = domain.CanDecideRegistration(domain.RegConfirmed, domain.DecisionReject)
	require.ErrorIs(t, err, domain.ErrConflict)
}
