// Package smtpmail hands letters to a mail server over SMTP, with the
// standard library only.
package smtpmail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// timeout bounds one whole conversation.
const timeout = 60 * time.Second

// Config is the mail server to use (BUYGO_SMTP_* and BUYGO_MAIL_FROM).
type Config struct {
	Host, Port, Username, Password string
	// From is the sender, with or without a display name.
	From string
	// Development allows a connection without TLS to a server on this
	// machine, and to no other.
	Development bool
}

// Sender sends one letter per connection.
type Sender struct {
	cfg  Config
	from *mail.Address
	// implicitTLS: TLS from the first byte (port 465). Otherwise STARTTLS,
	// which is required unless plain.
	implicitTLS, plain bool
	rootCAs            *x509.CertPool // nil: the system's
	timeout            time.Duration
}

// New returns a Sender; it connects to nothing.
func New(cfg Config) (*Sender, error) {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("BUYGO_MAIL_FROM is not a mail address: %w", err)
	}
	return &Sender{
		cfg: cfg, from: from, timeout: timeout,
		implicitTLS: cfg.Port == "465",
		plain:       cfg.Port != "465" && cfg.Development && (cfg.Host == "localhost" || cfg.Host == "127.0.0.1"),
	}, nil
}

// Send delivers m. A failure is a *notify.SendError.
func (s *Sender) Send(ctx context.Context, m notify.Message) error {
	data, err := s.compose(m)
	if err != nil {
		return &notify.SendError{Failure: notify.FailureMessage, Err: err}
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	c, err := s.connect(ctx)
	if err != nil {
		return &notify.SendError{Failure: notify.FailureConnection, Err: err}
	}
	defer func() { _ = c.Close() }()

	// A 4xx reply means later; what a 5xx one means depends on what was
	// refused, and what no reply means on whether the text was handed over.
	fail := func(step string, err error, on5xx, onSilence notify.Failure) error {
		failure := onSilence
		var reply *textproto.Error
		if errors.As(err, &reply) {
			switch {
			case reply.Code >= 400 && reply.Code < 500:
				failure = notify.FailureTemporary
			case reply.Code >= 500:
				failure = on5xx
			}
		}
		return &notify.SendError{Failure: failure, Err: fmt.Errorf("%s: %w", step, codeOnly(err))}
	}
	lost := notify.FailureConnection
	// A refused sender is the site's configuration, not this letter.
	if err := c.Mail(s.from.Address); err != nil {
		return fail("MAIL", err, lost, lost)
	}
	if err := c.Rcpt(m.To); err != nil {
		return fail("RCPT", err, notify.FailureRecipient, lost)
	}
	w, err := c.Data()
	if err != nil {
		return fail("DATA", err, notify.FailureMessage, lost)
	}
	if _, err := w.Write(data); err != nil {
		return fail("DATA", err, notify.FailureMessage, lost)
	}
	// Close sends the final dot and waits: from here the server may have the
	// letter.
	if err := w.Close(); err != nil {
		return fail("DATA", err, notify.FailureMessage, notify.FailureUnanswered)
	}
	_ = c.Quit() // the server has the letter
	return nil
}

// codeOnly drops the server's words from an error: they are logged, and may
// repeat the address or the password.
func codeOnly(err error) error {
	var reply *textproto.Error
	if errors.As(err, &reply) {
		return fmt.Errorf("reply %d", reply.Code)
	}
	var garbled textproto.ProtocolError
	if errors.As(err, &garbled) {
		return errors.New("the server's reply cannot be read")
	}
	return err
}

// connect dials, secures and logs in; ctx ends the whole conversation.
func (s *Sender) connect(ctx context.Context) (*smtp.Client, error) {
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.cfg.Host, s.cfg.Port))
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(deadline)
	}
	context.AfterFunc(ctx, func() { _ = raw.Close() })

	tlsConfig := &tls.Config{ServerName: s.cfg.Host, RootCAs: s.rootCAs, MinVersion: tls.VersionTLS12}
	conn := raw
	if s.implicitTLS {
		conn = tls.Client(raw, tlsConfig)
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("greeting: %w", codeOnly(err))
	}
	if err := s.secure(c, tlsConfig); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func (s *Sender) secure(c *smtp.Client, tlsConfig *tls.Config) error {
	if !s.implicitTLS && !s.plain {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the server offers no STARTTLS")
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("STARTTLS: %w", codeOnly(err))
		}
	}
	// A mail catcher on this machine may take letters without a login; any
	// other server is given the configured one.
	if ok, _ := c.Extension("AUTH"); !ok {
		if s.plain {
			return nil
		}
		return errors.New("the server offers no login")
	}
	if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
		return fmt.Errorf("login: %w", codeOnly(err))
	}
	return nil
}

// compose writes the letter: headers, then the UTF-8 text in base64.
func (s *Sender) compose(m notify.Message) ([]byte, error) {
	if to, err := mail.ParseAddress(m.To); err != nil || to.Address != m.To {
		return nil, errors.New("the recipient is not a plain address")
	}
	for _, v := range []string{m.To, m.Subject, m.MessageID, m.ListUnsubscribe} {
		if strings.ContainsAny(v, "\r\n\x00") {
			return nil, errors.New("a header holds a line break")
		}
	}
	var b strings.Builder
	header := func(name, value string) { b.WriteString(name + ": " + value + "\r\n") }
	header("From", s.from.String())
	header("To", "<"+m.To+">")
	// Each encoded word goes on a line of its own.
	header("Subject", strings.ReplaceAll(mime.BEncoding.Encode("utf-8", m.Subject), "?= =?", "?=\r\n =?"))
	header("Date", m.Date.Format(time.RFC1123Z))
	header("Message-ID", m.MessageID)
	if m.ListUnsubscribe != "" {
		header("List-Unsubscribe", "<"+m.ListUnsubscribe+">")
	}
	header("Auto-Submitted", "auto-generated")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "base64")
	b.WriteString("\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(m.Body, "\n", "\r\n")))
	for len(encoded) > 76 {
		b.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded + "\r\n")
	return []byte(b.String()), nil
}
