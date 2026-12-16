package mailer_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/adapters/mailer"
)

func TestSMTPMailer_RedactsRecipientAndRejectsMissingHost(t *testing.T) {
	mNoHost := mailer.NewSMTPMailer(mailer.SMTPConfig{})
	err := mNoHost.SendLoginCode(context.Background(), "secret-user@example.com", "123456", 10*time.Minute)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret-user@example.com")
	require.NotContains(t, err.Error(), "123456")

	// Unreachable closed port triggers redacted dial error with zero PII.
	mBadPort := mailer.NewSMTPMailer(mailer.SMTPConfig{
		Host: "127.0.0.1",
		Port: "1",
	})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err = mBadPort.SendLoginCode(ctx, "secret-user@example.com", "654321", 10*time.Minute)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret-user@example.com")
	require.NotContains(t, err.Error(), "654321")
}
