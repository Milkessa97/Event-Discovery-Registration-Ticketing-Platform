// Package mailer delivers core's secret-bearing emails (login codes and team invitations)
// directly via standard library net/smtp without placing secrets on RabbitMQ (ADR-0015).
package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"event-platform/services/core/internal/domain"
)

// SMTPConfig holds settings for local Mailpit or production SMTP relays.
type SMTPConfig struct {
	Host string
	Port string
	User string
	Pass string
	From string
}

// SMTPMailer implements app.AuthMailer using net/smtp and html/template.
type SMTPMailer struct {
	cfg SMTPConfig
}

var loginCodeTmpl = template.Must(template.New("login_code").Parse(`<!DOCTYPE html>
<html>
<body style="font-family: sans-serif; color: #111827; line-height: 1.5;">
  <h2 style="margin-bottom: 8px;">Your sign-in code</h2>
  <p>Use this 6-digit code to finish signing in. It expires in {{.Minutes}} minutes.</p>
  <p style="font-size: 28px; font-weight: bold; letter-spacing: 6px; margin: 20px 0;">{{.Code}}</p>
  <p style="color: #6b7280; font-size: 13px;">If you did not request this code, you can ignore this email.</p>
</body>
</html>`))

var inviteTmpl = template.Must(template.New("org_invite").Parse(`<!DOCTYPE html>
<html>
<body style="font-family: sans-serif; color: #111827; line-height: 1.5;">
  <h2 style="margin-bottom: 8px;">Team invitation: {{.OrgName}}</h2>
  <p>You have been invited to join <strong>{{.OrgName}}</strong> as <strong>{{.Role}}</strong>.</p>
  <p style="margin: 20px 0;"><a href="{{.InviteURL}}" style="display: inline-block; padding: 10px 18px; background: #111827; color: #ffffff; text-decoration: none; border-radius: 6px;">Accept invitation</a></p>
  <p style="color: #6b7280; font-size: 13px;">This invitation expires on {{.ExpiresAt}}. Sign in using the invited email address to accept it.</p>
</body>
</html>`))

// NewSMTPMailer creates an SMTPMailer from cfg.
func NewSMTPMailer(cfg SMTPConfig) *SMTPMailer {
	if cfg.Port == "" {
		cfg.Port = "1025"
	}
	if cfg.From == "" {
		cfg.From = "no-reply@events.local"
	}
	return &SMTPMailer{cfg: cfg}
}

// SendLoginCode renders and emails a 6-digit login code outside any database transaction.
func (m *SMTPMailer) SendLoginCode(ctx context.Context, toEmail, code string, ttl time.Duration) error {
	if strings.TrimSpace(m.cfg.Host) == "" {
		return errors.New("SMTP_HOST is required to send emails")
	}

	minutes := max(1, int(ttl.Minutes()))
	var body bytes.Buffer
	if err := loginCodeTmpl.Execute(&body, struct {
		Code    string
		Minutes int
	}{
		Code:    code,
		Minutes: minutes,
	}); err != nil {
		return fmt.Errorf("render login code email: %w", err)
	}

	msg := buildMIME(m.cfg.From, toEmail, "Your event platform sign-in code", body.String())
	return m.send(ctx, toEmail, msg)
}

// SendOrganizationInvitation renders and emails a team invitation link outside any DB transaction.
func (m *SMTPMailer) SendOrganizationInvitation(
	ctx context.Context,
	toEmail, orgName string,
	role domain.OrgRole,
	inviteURL string,
	expiresAt time.Time,
) error {
	if strings.TrimSpace(m.cfg.Host) == "" {
		return errors.New("SMTP_HOST is required to send emails")
	}

	var body bytes.Buffer
	if err := inviteTmpl.Execute(&body, struct {
		OrgName   string
		Role      string
		InviteURL string
		ExpiresAt string
	}{
		OrgName:   orgName,
		Role:      string(role),
		InviteURL: inviteURL,
		ExpiresAt: expiresAt.UTC().Format("2006-01-02 15:04 UTC"),
	}); err != nil {
		return fmt.Errorf("render invitation email: %w", err)
	}

	msg := buildMIME(m.cfg.From, toEmail, "You're invited to "+orgName, body.String())
	return m.send(ctx, toEmail, msg)
}

func (m *SMTPMailer) send(ctx context.Context, toEmail string, rawMsg []byte) error {
	addr := net.JoinHostPort(m.cfg.Host, m.cfg.Port)
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return redactSMTPError("dial", err)
	}

	// Ensure deadline propagates to SMTP handshakes and writes so slow relays fail fast.
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return redactSMTPError("connect", err)
	}
	defer func() { _ = client.Close() }()

	if ok, _ := client.Extension("STARTTLS"); ok {
		tlsCfg := &tls.Config{
			ServerName: m.cfg.Host,
			MinVersion: tls.VersionTLS12,
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return redactSMTPError("starttls", err)
		}
	} else if m.cfg.User != "" {
		// Refuse to transmit SMTP credentials over plaintext connections.
		return errors.New("smtp relay does not advertise STARTTLS for authenticated delivery")
	}

	if m.cfg.User != "" {
		auth := smtp.PlainAuth("", m.cfg.User, m.cfg.Pass, m.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return redactSMTPError("auth", err)
		}
	}

	if err := client.Mail(m.cfg.From); err != nil {
		return redactSMTPError("mail_from", err)
	}
	if err := client.Rcpt(toEmail); err != nil {
		return redactSMTPError("rcpt_to", err)
	}

	wc, err := client.Data()
	if err != nil {
		return redactSMTPError("data_start", err)
	}
	if _, err := wc.Write(rawMsg); err != nil {
		_ = wc.Close()
		return redactSMTPError("data_write", err)
	}
	if err := wc.Close(); err != nil {
		return redactSMTPError("data_close", err)
	}
	if err := client.Quit(); err != nil {
		return redactSMTPError("quit", err)
	}
	return nil
}

// redactSMTPError drops server response text (such as echoed recipient emails in RCPT TO)
// and keeps only the stage and numeric SMTP reply code so logs never capture PII.
func redactSMTPError(stage string, err error) error {
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		return fmt.Errorf("smtp %s rejected with code %d", stage, tpErr.Code)
	}
	return fmt.Errorf("smtp %s failed", stage)
}

func buildMIME(from, to, subject, htmlBody string) []byte {
	var b strings.Builder
	b.WriteString("From: " + sanitizeHeader(from) + "\r\n")
	b.WriteString("To: " + sanitizeHeader(to) + "\r\n")
	b.WriteString("Subject: " + sanitizeHeader(subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n")
	b.WriteString("\r\n")
	b.WriteString(htmlBody)
	return []byte(b.String())
}

// sanitizeHeader strips CR/LF to prevent SMTP header injection.
func sanitizeHeader(v string) string {
	v = strings.ReplaceAll(v, "\r", "")
	return strings.ReplaceAll(v, "\n", "")
}
