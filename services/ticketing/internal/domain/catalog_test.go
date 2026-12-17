package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/ticketing/internal/domain"
)

func TestComputeAvailabilityBuckets(t *testing.T) {
	require.Equal(t, domain.AvailabilityAvailable, domain.ComputeAvailability(nil, 500, 0))

	cap10 := int32(10)
	require.Equal(t, domain.AvailabilityAvailable, domain.ComputeAvailability(&cap10, 4, 0))
	require.Equal(t, domain.AvailabilityFewLeft, domain.ComputeAvailability(&cap10, 5, 0))
	require.Equal(t, domain.AvailabilityFewLeft, domain.ComputeAvailability(&cap10, 8, 1))
	require.Equal(t, domain.AvailabilitySoldOut, domain.ComputeAvailability(&cap10, 9, 1))

	cap100 := int32(100)
	require.Equal(t, domain.AvailabilityAvailable, domain.ComputeAvailability(&cap100, 89, 0))
	require.Equal(t, domain.AvailabilityFewLeft, domain.ComputeAvailability(&cap100, 90, 0))
}

func TestMoneyCapacityWindowAndQuestionValidation(t *testing.T) {
	m, err := domain.ValidateMoney(0, "")
	require.NoError(t, err)
	require.Equal(t, "ETB", m.Currency)

	_, err = domain.ValidateMoney(-1, "ETB")
	require.ErrorIs(t, err, domain.ErrValidation)

	_, err = domain.ValidateMoney(100, "et")
	require.ErrorIs(t, err, domain.ErrValidation)

	negCap := int32(-1)
	require.ErrorIs(t, domain.ValidateTicketCapacity(&negCap), domain.ErrValidation)

	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	require.ErrorIs(t, domain.ValidateSalesWindow(&now, &past), domain.ErrValidation)

	// Non-choice question rejects options; choice question requires >= 2 unique options.
	_, err = domain.ValidateQuestions([]domain.QuestionInput{
		{Label: "University", QuestionType: "short_text", Options: []string{"A", "B"}},
	})
	require.ErrorIs(t, err, domain.ErrValidation)

	_, err = domain.ValidateQuestions([]domain.QuestionInput{
		{Label: "Track", QuestionType: "single_choice", Options: []string{"Backend", "backend"}},
	})
	require.ErrorIs(t, err, domain.ErrValidation)

	qs, err := domain.ValidateQuestions([]domain.QuestionInput{
		{Label: "Track", QuestionType: "single_choice", Required: true, Options: []string{"Backend", "Cloud"}},
		{Label: "Experience", QuestionType: "number", Required: false},
	})
	require.NoError(t, err)
	require.Len(t, qs, 2)
	require.Equal(t, []string{"Backend", "Cloud"}, qs[0].Options)
	require.Equal(t, int32(1), qs[1].Position)
}
