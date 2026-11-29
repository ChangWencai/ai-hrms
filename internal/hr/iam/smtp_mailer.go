package iam

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// SMTPMailer sends invitations and verification codes through an SMTP server.
//
// 同时支持两种加密方式:
//   - 465 端口:隐式 TLS(QQ 邮箱、腾讯企业邮常用)
//   - 587 端口:先明文连接再 STARTTLS
//
// QQ 邮箱要求使用「授权码」而非登录密码,需在邮箱设置中开启 SMTP 服务后获取。
type SMTPMailer struct {
	addr            string
	host            string
	username        string
	password        string
	from            string
	fromName        string
	useTLS          bool
	timeout         time.Duration
	webPublicOrigin string
}

// SMTPConfig configures the SMTP mailer.
type SMTPConfig struct {
	Addr                  string
	Username              string
	Password              string
	From                  string
	FromName              string
	UseTLS                bool
	WebPublicOrigin       string
	RequireHTTPSWebOrigin bool
}

// NewSMTPMailer builds the SMTP mailer.
func NewSMTPMailer(config SMTPConfig) (*SMTPMailer, error) {
	addr := strings.TrimSpace(config.Addr)
	from := strings.TrimSpace(config.From)
	if addr == "" || from == "" {
		return nil, errors.New("smtp requires address and from")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, errors.New("smtp address must be host:port")
	}
	webPublicOrigin, err := parseInvitationWebOrigin(config.WebPublicOrigin, config.RequireHTTPSWebOrigin)
	if err != nil {
		return nil, err
	}
	fromName := strings.TrimSpace(config.FromName)
	if fromName == "" {
		fromName = "AI Native HR"
	}
	return &SMTPMailer{
		addr: addr, host: host,
		username: strings.TrimSpace(config.Username),
		password: strings.TrimSpace(config.Password),
		from:     from, fromName: fromName,
		useTLS: config.UseTLS, timeout: 15 * time.Second,
		webPublicOrigin: webPublicOrigin,
	}, nil
}

func parseInvitationWebOrigin(raw string, requireHTTPS bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" && !requireHTTPS {
		raw = "http://127.0.0.1:5173"
	}
	origin, err := url.Parse(raw)
	if err != nil || origin.Hostname() == "" || origin.User != nil ||
		(origin.Path != "" && origin.Path != "/") || origin.RawPath != "" ||
		origin.RawQuery != "" || origin.ForceQuery || strings.Contains(raw, "#") ||
		(origin.Scheme != "https" && (requireHTTPS || origin.Scheme != "http")) {
		if requireHTTPS {
			return "", errors.New("HR_WEB_PUBLIC_ORIGIN must be an HTTPS origin without a path, query, or fragment in production")
		}
		return "", errors.New("HR_WEB_PUBLIC_ORIGIN must be an HTTP(S) origin without a path, query, or fragment")
	}
	return origin.Scheme + "://" + origin.Host, nil
}

// SendInvitation emails a tenant invitation.
func (m *SMTPMailer) SendInvitation(ctx context.Context, message InvitationMessage) error {
	if message.TenantID == "" || message.InvitationID == "" || message.Token == "" {
		return errors.New("invitation email is missing join credentials")
	}
	subject := fmt.Sprintf("加入 %s 的邀请", message.TenantName)
	return m.send(ctx, message.Email, subject, m.invitationBody(message))
}

func (m *SMTPMailer) invitationBody(message InvitationMessage) string {
	link := m.webPublicOrigin + "/join#tenantId=" + url.QueryEscape(message.TenantID) +
		"&invitationId=" + url.QueryEscape(message.InvitationID) + "&token=" + url.QueryEscape(message.Token)
	return fmt.Sprintf("你被邀请加入 %s。\r\n\r\n请打开下方专属链接，登录并验证受邀邮箱后接受邀请：\r\n%s\r\n\r\n有效期至：%s UTC\r\n请勿转发此链接。\r\n",
		message.TenantName, link, message.ExpiresAt.UTC().Format("2006-01-02 15:04"))
}

// SendEmailVerificationCode emails a verification code.
func (m *SMTPMailer) SendEmailVerificationCode(ctx context.Context, message VerificationMessage) error {
	subject := "邮箱验证码"
	body := fmt.Sprintf("你的邮箱验证码是：%s\n有效期至：%s\n",
		message.Code, message.ExpiresAt.Format("2006-01-02 15:04"))
	return m.send(ctx, message.Email, subject, body)
}

func (m *SMTPMailer) send(ctx context.Context, recipient, subject, body string) error {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return errors.New("recipient email is required")
	}
	payload := m.buildMessage(recipient, subject, body)
	client, err := m.dial(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if m.username != "" {
		auth := smtp.PlainAuth("", m.username, m.password, m.host)
		if authErr := client.Auth(auth); authErr != nil {
			return errors.New("smtp authentication failed")
		}
	}
	if err := client.Mail(m.from); err != nil {
		return errors.New("smtp rejected the sender")
	}
	if err := client.Rcpt(recipient); err != nil {
		return errors.New("smtp rejected the recipient")
	}
	writer, err := client.Data()
	if err != nil {
		return errors.New("smtp could not start message body")
	}
	if _, err := writer.Write([]byte(payload)); err != nil {
		_ = writer.Close()
		return errors.New("smtp could not write message body")
	}
	if err := writer.Close(); err != nil {
		return errors.New("smtp could not finish message body")
	}
	if err := client.Quit(); err != nil {
		return errors.New("smtp could not end the session")
	}
	return nil
}

// dial connects with implicit TLS (port 465) or STARTTLS (port 587).
func (m *SMTPMailer) dial(ctx context.Context) (*smtp.Client, error) {
	dialer := &net.Dialer{Timeout: m.timeout}
	implicitTLS := m.useTLS && strings.HasSuffix(m.addr, ":465")
	if implicitTLS {
		connection, err := tls.DialWithDialer(dialer, "tcp", m.addr, &tls.Config{
			ServerName: m.host, MinVersion: tls.VersionTLS12,
		})
		if err != nil {
			return nil, errors.New("smtp connection failed")
		}
		client, err := smtp.NewClient(connection, m.host)
		if err != nil {
			_ = connection.Close()
			return nil, errors.New("smtp handshake failed")
		}
		return client, nil
	}
	connection, err := dialer.DialContext(ctx, "tcp", m.addr)
	if err != nil {
		return nil, errors.New("smtp connection failed")
	}
	client, err := smtp.NewClient(connection, m.host)
	if err != nil {
		_ = connection.Close()
		return nil, errors.New("smtp handshake failed")
	}
	if m.useTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}); err != nil {
				_ = client.Close()
				return nil, errors.New("smtp starttls failed")
			}
		}
	}
	return client, nil
}

// buildMessage renders a minimal RFC5322 message with UTF-8 subject.
func (m *SMTPMailer) buildMessage(recipient, subject, body string) string {
	from := fmt.Sprintf("%s <%s>", mime.QEncoding.Encode("utf-8", m.fromName), m.from)
	headers := []string{
		"From: " + from,
		"To: " + recipient,
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
		"Date: " + time.Now().UTC().Format(time.RFC1123Z),
	}
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body + "\r\n"
}
