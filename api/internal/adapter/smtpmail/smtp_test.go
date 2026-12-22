package smtpmail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"mime"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// server is just enough of an SMTP server.
type server struct {
	cert     tls.Certificate
	implicit bool
	startTLS bool // offer STARTTLS
	noAuth   bool // offer no AUTH
	replies  map[string]string
	hang     string // the command that is never answered

	port string
	mu   sync.Mutex
	got  []string // commands, AUTH included
	data string
}

func newCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:    x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// start listens and returns a sender that trusts the server.
func (s *server) start(t *testing.T, development bool) *Sender {
	t.Helper()
	cert, pool := newCert(t)
	s.cert = cert
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var wg sync.WaitGroup
	var conns []net.Conn
	t.Cleanup(func() {
		_ = l.Close()
		s.mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		s.mu.Unlock()
		wg.Wait()
	})
	wg.Go(func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			conns = append(conns, c)
			s.mu.Unlock()
			wg.Go(func() { s.serve(c) })
		}
	})
	_, s.port, err = net.SplitHostPort(l.Addr().String())
	require.NoError(t, err)
	sender, err := New(Config{Host: "127.0.0.1", Port: s.port, Username: "user", Password: "secret",
		From: "BuyGo <no-reply@example.com>", Development: development})
	require.NoError(t, err)
	sender.rootCAs = pool
	sender.implicitTLS = s.implicit
	sender.timeout = 3 * time.Second
	return sender
}

func (s *server) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	secure := func() {
		c = tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
	}
	if s.implicit {
		secure()
	}
	r := bufio.NewReader(c)
	say := func(line string) { _, _ = io.WriteString(c, line+"\r\n") }
	if s.hang == "greeting" {
		_, _ = r.ReadString('\n')
		return
	}
	say("220 test")
	encrypted := s.implicit
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb, _, _ := strings.Cut(strings.ToUpper(line), " ")
		s.mu.Lock()
		s.got = append(s.got, line)
		s.mu.Unlock()
		if verb == s.hang {
			_, _ = r.ReadString('\n')
			return
		}
		if reply, ok := s.replies[verb]; ok {
			say(reply)
			continue
		}
		switch verb {
		case "EHLO":
			say("250-test")
			if s.startTLS && !encrypted {
				say("250-STARTTLS")
			}
			if !s.noAuth {
				say("250-AUTH PLAIN")
			}
			say("250 8BITMIME")
		case "STARTTLS":
			say("220 go")
			secure()
			r, encrypted = bufio.NewReader(c), true
		case "AUTH":
			say("235 ok")
		case "DATA":
			say("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			if s.hang == "END" {
				_, _ = r.ReadString('\n')
				return
			}
			if s.hang == "DROP" {
				return
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			if reply, ok := s.replies["END"]; ok {
				say(reply)
				continue
			}
			say("250 queued")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *server) sent() (commands, data string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.got, "\n"), s.data
}

var letter = notify.Message{
	To: "member@example.org", Subject: "「" + strings.Repeat("很長的團購標題", 8) + "」付款已確認",
	Body: "一行\n第二行 https://example.org/g/1/order\n", MessageID: "<a1@example.org>",
	ListUnsubscribe: "https://example.org/notifications/off/t/activity",
	Date:            time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
}

func TestRule_NT09_LetterIsPlainTextOverTLS(t *testing.T) {
	for name, s := range map[string]*server{"STARTTLS": {startTLS: true}, "implicit TLS": {implicit: true}} {
		t.Run(name, func(t *testing.T) {
			sender := s.start(t, false)
			require.NoError(t, sender.Send(context.Background(), letter))
			commands, data := s.sent()
			assert.Contains(t, commands, "AUTH PLAIN")
			assert.Contains(t, commands, "MAIL FROM:<no-reply@example.com>")
			assert.Contains(t, commands, "RCPT TO:<member@example.org>")
			if name == "STARTTLS" {
				assert.Less(t, strings.Index(commands, "STARTTLS"), strings.Index(commands, "AUTH"), "the password goes encrypted")
			}

			m, err := mail.ReadMessage(strings.NewReader(data))
			require.NoError(t, err)
			subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
			require.NoError(t, err)
			assert.Equal(t, letter.Subject, subject)
			for line := range strings.SplitSeq(data, "\r\n") {
				assert.LessOrEqual(t, len(line), 100)
			}
			assert.Equal(t, `"BuyGo" <no-reply@example.com>`, m.Header.Get("From"))
			assert.Equal(t, "<member@example.org>", m.Header.Get("To"))
			assert.Equal(t, "<a1@example.org>", m.Header.Get("Message-ID"))
			assert.Equal(t, "<https://example.org/notifications/off/t/activity>", m.Header.Get("List-Unsubscribe"))
			assert.Equal(t, "auto-generated", m.Header.Get("Auto-Submitted"))
			assert.Equal(t, "text/plain; charset=utf-8", m.Header.Get("Content-Type"))
			body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, m.Body))
			require.NoError(t, err)
			assert.Equal(t, "一行\r\n第二行 https://example.org/g/1/order\r\n", string(body))
		})
	}
}

// Without TLS nothing is sent, except in development to this machine.
func TestRule_NT09_PlainOnlyInDevelopmentToThisMachine(t *testing.T) {
	s := &server{noAuth: true}
	sender := s.start(t, false)
	assertFailure(t, sender.Send(context.Background(), letter), notify.FailureConnection)
	commands, data := s.sent()
	assert.NotContains(t, commands, "MAIL")
	assert.NotContains(t, commands, "AUTH")
	assert.Empty(t, data)

	s = &server{noAuth: true}
	require.NoError(t, s.start(t, true).Send(context.Background(), letter))

	for _, c := range []struct {
		host, port string
		dev, plain bool
	}{
		{"localhost", "1025", true, true}, {"127.0.0.1", "25", true, true}, {"localhost", "465", true, false},
		{"localhost", "1025", false, false}, {"mail.example.com", "25", true, false}, {"127.0.0.2", "25", true, false},
	} {
		got, err := New(Config{Host: c.host, Port: c.port, From: "a@example.com", Development: c.dev})
		require.NoError(t, err)
		assert.Equal(t, c.plain, got.plain, "%+v", c)
		assert.Equal(t, c.port == "465", got.implicitTLS, "%+v", c)
	}
}

func assertFailure(t *testing.T, err error, want notify.Failure) {
	t.Helper()
	var se *notify.SendError
	if assert.ErrorAs(t, err, &se) {
		assert.Equal(t, want, se.Failure, "%v", err)
		assert.NotContains(t, se.Error(), "example.org", "no address in the error")
	}
}

// What the server says decides what happens to the letter (NT-07).
func TestRule_NT07_RepliesAreClassified(t *testing.T) {
	refused := func(code string) string { return code + " <member@example.org> no" }
	for name, c := range map[string]struct {
		replies map[string]string
		want    notify.Failure
	}{
		"login refused":      {map[string]string{"AUTH": "535 bad password"}, notify.FailureConnection},
		"login later":        {map[string]string{"AUTH": "454 later"}, notify.FailureConnection},
		"sender refused":     {map[string]string{"MAIL": "550 no"}, notify.FailureConnection},
		"sender later":       {map[string]string{"MAIL": "451 later"}, notify.FailureTemporary},
		"address refused":    {map[string]string{"RCPT": refused("550")}, notify.FailureRecipient},
		"address later":      {map[string]string{"RCPT": refused("450")}, notify.FailureTemporary},
		"data later":         {map[string]string{"DATA": "452 full"}, notify.FailureTemporary},
		"letter refused":     {map[string]string{"END": refused("554")}, notify.FailureMessage},
		"letter later":       {map[string]string{"END": "421 later"}, notify.FailureTemporary},
		"server unreachable": {nil, notify.FailureConnection},
	} {
		t.Run(name, func(t *testing.T) {
			s := &server{startTLS: true, replies: c.replies}
			sender := s.start(t, false)
			if c.replies == nil {
				sender.cfg.Port = "1" // nothing listens there
			}
			assertFailure(t, sender.Send(context.Background(), letter), c.want)
		})
	}
	t.Run("certificate not trusted", func(t *testing.T) {
		sender := (&server{startTLS: true}).start(t, false)
		sender.rootCAs = x509.NewCertPool()
		assertFailure(t, sender.Send(context.Background(), letter), notify.FailureConnection)
	})
	t.Run("a letter that cannot be written", func(t *testing.T) {
		sender := (&server{startTLS: true}).start(t, false)
		for _, to := range []string{"a@example.org\r\nBcc: b@example.org", "Name <a@example.org>", ""} {
			m := letter
			m.To = to
			assertFailure(t, sender.Send(context.Background(), m), notify.FailureMessage)
		}
	})
}

// Once the text is handed over, silence may mean the server has the letter.
func TestRule_NT07_NoReplyAfterTheText(t *testing.T) {
	for _, at := range []string{"END", "DROP"} {
		s := &server{startTLS: true, hang: at}
		sender := s.start(t, false)
		sender.timeout = 300 * time.Millisecond
		assertFailure(t, sender.Send(context.Background(), letter), notify.FailureUnanswered)
	}
}

// What the server says may repeat the address or the password: an error,
// which is logged, carries the reply's code alone.
func TestRule_NT07_ErrorsCarryTheCodeOnly(t *testing.T) {
	const words = " user secret c2VjcmV0 <member@example.org>"
	for name, replies := range map[string]map[string]string{
		"at login":       {"AUTH": "535" + words},
		"a second round": {"AUTH": "334 " + base64.StdEncoding.EncodeToString([]byte(words))},
		"at EHLO":        {"EHLO": "554" + words, "HELO": "554" + words},
		"at STARTTLS":    {"STARTTLS": "454" + words},
		"not a reply":    {"AUTH": "secret"},
		"at MAIL":        {"MAIL": "550" + words},
		"at RCPT":        {"RCPT": "550" + words},
		"at the end":     {"END": "554" + words},
		"garbled":        {"RCPT": "secret member@example.org"},
	} {
		t.Run(name, func(t *testing.T) {
			s := &server{startTLS: true, replies: replies}
			err := s.start(t, false).Send(context.Background(), letter)
			require.Error(t, err)
			for _, leak := range []string{"secret", "c2VjcmV0", "member", "user secret"} {
				assert.NotContains(t, err.Error(), leak)
			}
		})
	}
}

// Outside development the login is never skipped: a server that offers none
// while there is a password to give is not the one configured.
func TestRule_NT09_NoLoginOfferedFails(t *testing.T) {
	s := &server{startTLS: true, noAuth: true}
	assertFailure(t, s.start(t, false).Send(context.Background(), letter), notify.FailureConnection)
	commands, data := s.sent()
	assert.NotContains(t, commands, "MAIL")
	assert.Empty(t, data)
}

// A server that stops answering, or a shutdown, ends the conversation.
func TestRule_NT07_ConversationIsBounded(t *testing.T) {
	for _, at := range []string{"greeting", "RCPT"} {
		s := &server{startTLS: true, hang: at}
		sender := s.start(t, false)
		sender.timeout = 300 * time.Millisecond
		start := time.Now()
		assertFailure(t, sender.Send(context.Background(), letter), notify.FailureConnection)
		assert.Less(t, time.Since(start), 2*time.Second, at)

		ctx, cancel := context.WithCancel(context.Background())
		sender.timeout = time.Minute
		time.AfterFunc(200*time.Millisecond, cancel)
		start = time.Now()
		assertFailure(t, sender.Send(ctx, letter), notify.FailureConnection)
		assert.Less(t, time.Since(start), 2*time.Second, at)
	}
}
