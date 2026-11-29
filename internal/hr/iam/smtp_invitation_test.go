package iam

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSMTPInvitationLinkUsesWebOriginAndFragment(t *testing.T) {
	mailer, err := NewSMTPMailer(SMTPConfig{
		Addr: "smtp.example.test:465", From: "sender@example.test",
		WebPublicOrigin: "https://web.example.test/", RequireHTTPSWebOrigin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := mailer.invitationBody(InvitationMessage{
		TenantName: "企业", TenantID: "t_123", InvitationID: "inv_456",
		Token: "test+token&value", ExpiresAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	})
	for line := range strings.SplitSeq(body, "\r\n") {
		if !strings.HasPrefix(line, "https://") {
			continue
		}
		link, parseErr := url.Parse(line)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		if link.Host != "web.example.test" || link.Path != "/join" || link.RawQuery != "" {
			t.Fatal("join destination must be the configured Web origin with no query")
		}
		_, fragment, _ := strings.Cut(line, "#")
		params, fragmentErr := url.ParseQuery(fragment)
		if fragmentErr != nil || params.Get("tenantId") != "t_123" ||
			params.Get("invitationId") != "inv_456" || params.Get("token") != "test+token&value" {
			t.Fatal("join fragment did not preserve the three acceptance fields")
		}
		return
	}
	t.Fatal("invitation email did not contain a join link")
}

func TestProductionInvitationWebOriginRejectsUnsafeConfiguration(t *testing.T) {
	for _, origin := range []string{
		"", "http://web.example.test", "https://user@web.example.test",
		"https://web.example.test/app", "https://web.example.test/?a=b", "https://web.example.test/#join",
	} {
		if _, err := parseInvitationWebOrigin(origin, true); err == nil {
			t.Errorf("accepted invalid production Web origin %q", origin)
		}
	}
}
