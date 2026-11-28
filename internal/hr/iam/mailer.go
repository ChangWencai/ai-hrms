package iam

import (
	"context"
	"log/slog"
	"sync"
)

// LogMailer records deliveries without secrets so production logs stay safe.
type LogMailer struct {
	log *slog.Logger
}

// NewLogMailer builds a production-safe mailer placeholder.
func NewLogMailer(log *slog.Logger) *LogMailer {
	if log == nil {
		log = slog.Default()
	}
	return &LogMailer{log: log}
}

// SendInvitation records that an invitation was queued.
func (m *LogMailer) SendInvitation(_ context.Context, message InvitationMessage) error {
	m.log.Info("invitation queued", "tenant", message.TenantName, "recipientDomain", emailDomain(message.Email))
	return nil
}

// SendEmailVerificationCode records that a verification code was queued.
func (m *LogMailer) SendEmailVerificationCode(_ context.Context, message VerificationMessage) error {
	m.log.Info("email verification code queued", "recipientDomain", emailDomain(message.Email))
	return nil
}

// SendOnboardingNotice records an onboarding notice without secrets.
func (m *LogSMS) SendOnboardingNotice(_ context.Context, phone, _ string, company string) error {
	last := ""
	if len(phone) >= 4 {
		last = phone[len(phone)-4:]
	}
	m.log.Info("onboarding sms queued", "phoneLast4", last, "company", company)
	return nil
}

func emailDomain(email string) string {
	for index := 0; index < len(email); index++ {
		if email[index] == '@' {
			return email[index+1:]
		}
	}
	return ""
}

// DevMailer records deliveries in memory and logs them. It must only be used in
// the embedded local profile.
type DevMailer struct {
	mu            sync.Mutex
	invitations   []InvitationMessage
	verifications []VerificationMessage
	log           *slog.Logger
}

// NewDevMailer builds a development mailer that exposes delivered messages.
func NewDevMailer(log *slog.Logger) *DevMailer {
	if log == nil {
		log = slog.Default()
	}
	return &DevMailer{log: log}
}

// SendInvitation stores and logs the invitation token.
func (m *DevMailer) SendInvitation(_ context.Context, message InvitationMessage) error {
	m.mu.Lock()
	m.invitations = append(m.invitations, message)
	m.mu.Unlock()
	m.log.Warn("development invitation delivered", "tenant", message.TenantName, "email", message.Email, "token", message.Token)
	return nil
}

// SendEmailVerificationCode stores and logs the verification code.
func (m *DevMailer) SendEmailVerificationCode(_ context.Context, message VerificationMessage) error {
	m.mu.Lock()
	m.verifications = append(m.verifications, message)
	m.mu.Unlock()
	m.log.Warn("development verification code delivered", "email", message.Email, "code", message.Code)
	return nil
}

// Invitations returns delivered invitation messages.
func (m *DevMailer) Invitations() []InvitationMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]InvitationMessage(nil), m.invitations...)
}

// Verifications returns delivered verification messages.
func (m *DevMailer) Verifications() []VerificationMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]VerificationMessage(nil), m.verifications...)
}

// LastInvitation returns the most recent invitation, if any.
func (m *DevMailer) LastInvitation() (InvitationMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.invitations) == 0 {
		return InvitationMessage{}, false
	}
	return m.invitations[len(m.invitations)-1], true
}

// LastVerification returns the most recent verification message, if any.
func (m *DevMailer) LastVerification() (VerificationMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.verifications) == 0 {
		return VerificationMessage{}, false
	}
	return m.verifications[len(m.verifications)-1], true
}

// LogSMS records SMS verification sends without the code.
type LogSMS struct {
	log *slog.Logger
}

// NewLogSMS builds a production-safe SMS sender placeholder.
func NewLogSMS(log *slog.Logger) *LogSMS {
	if log == nil {
		log = slog.Default()
	}
	return &LogSMS{log: log}
}

// SendVerificationCode records that a verification code was queued.
func (m *LogSMS) SendVerificationCode(_ context.Context, phone, _, purpose string) error {
	last := ""
	if len(phone) >= 4 {
		last = phone[len(phone)-4:]
	}
	m.log.Info("phone verification queued", "phoneLast4", last, "purpose", purpose)
	return nil
}
