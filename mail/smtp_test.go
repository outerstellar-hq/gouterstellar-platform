package mail

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type capturedEmail struct {
	from string
	to   []string
	data string
}

// fakeSMTPServer accepts plaintext SMTP deliveries without advertising AUTH
// or STARTTLS and records each DATA payload for assertions.
type fakeSMTPServer struct {
	listener net.Listener
	mu       sync.Mutex
	messages []capturedEmail
	wg       sync.WaitGroup
}

func startFakeSMTP(t *testing.T) *fakeSMTPServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &fakeSMTPServer{listener: listener}
	server.wg.Add(1)
	go func() {
		defer server.wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			server.wg.Add(1)
			go func() {
				defer server.wg.Done()
				server.handle(conn)
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		server.wg.Wait()
	})
	return server
}

func (s *fakeSMTPServer) port() int {
	return s.listener.Addr().(*net.TCPAddr).Port
}

func (s *fakeSMTPServer) captured() []capturedEmail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]capturedEmail, len(s.messages))
	copy(out, s.messages)
	return out
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
	write := func(line string) {
		_, _ = writer.WriteString(line + "\r\n")
		_ = writer.Flush()
	}
	write("220 localhost ESMTP")

	var current capturedEmail
	var dataLines []string
	inData := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if inData {
			if line == "." {
				inData = false
				current.data = strings.Join(dataLines, "\r\n")
				s.mu.Lock()
				s.messages = append(s.messages, current)
				s.mu.Unlock()
				current = capturedEmail{}
				dataLines = nil
				write("250 2.0.0 OK queued")
				continue
			}
			if strings.HasPrefix(line, "..") {
				line = line[1:]
			}
			dataLines = append(dataLines, line)
			continue
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			write("250-localhost")
			write("250 HELP")
		case strings.HasPrefix(upper, "HELO"):
			write("250 localhost")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			current.from = strings.Trim(strings.TrimSpace(line[len("MAIL FROM:"):]), "<>")
			write("250 2.1.0 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			recipient := strings.Trim(strings.TrimSpace(line[len("RCPT TO:"):]), "<>")
			current.to = append(current.to, recipient)
			write("250 2.1.5 OK")
		case upper == "DATA":
			inData = true
			write("354 End data with <CR><LF>.<CR><LF>")
		case upper == "QUIT":
			write("221 2.0.0 Bye")
			return
		case upper == "RSET":
			current = capturedEmail{}
			write("250 OK")
		case upper == "NOOP":
			write("250 OK")
		default:
			write("500 unrecognized command")
		}
	}
}

func TestSMTPSendHTMLOnly(t *testing.T) {
	server := startFakeSMTP(t)
	sender, err := NewSMTP(Config{
		Host: "127.0.0.1", Port: server.port(),
		From: "noreply@example.test", TLS: TLSNone, Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}

	err = sender.Send(context.Background(), Message{
		To:      []string{"alice@example.test"},
		Subject: "Reset your password",
		HTML:    `<p>Reset <a href="https://example.test/reset/abc">here</a></p>`,
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	messages := server.captured()
	if len(messages) != 1 {
		t.Fatalf("captured %d messages; want 1", len(messages))
	}
	message := messages[0]
	if message.from != "noreply@example.test" {
		t.Fatalf("envelope from = %q", message.from)
	}
	if len(message.to) != 1 || message.to[0] != "alice@example.test" {
		t.Fatalf("envelope recipients = %v", message.to)
	}
	for _, want := range []string{
		"From: <noreply@example.test>", "To: <alice@example.test>", "Subject: Reset your password",
		"text/html", "https://example.test/reset/abc",
	} {
		if !strings.Contains(message.data, want) {
			t.Fatalf("message missing %q:\n%s", want, message.data)
		}
	}
}

func TestSMTPSendTextAndHTMLAlternatives(t *testing.T) {
	server := startFakeSMTP(t)
	sender, err := NewSMTP(Config{
		Host: "127.0.0.1", Port: server.port(),
		From: "noreply@example.test", TLS: TLSNone, Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}

	err = sender.Send(context.Background(), Message{
		To:      []string{"alice@example.test", "Bob <bob@example.test>"},
		Subject: "Hello",
		Text:    "plain body",
		HTML:    "<p>html body</p>",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	messages := server.captured()
	if len(messages) != 1 {
		t.Fatalf("captured %d messages; want 1", len(messages))
	}
	if len(messages[0].to) != 2 || messages[0].to[0] != "alice@example.test" || messages[0].to[1] != "bob@example.test" {
		t.Fatalf("envelope recipients = %v", messages[0].to)
	}
	data := messages[0].data
	if !strings.Contains(strings.ToLower(data), "multipart/alternative") {
		t.Fatalf("message is not multipart/alternative:\n%s", data)
	}
	for _, want := range []string{"plain body", "html body"} {
		if !strings.Contains(data, want) {
			t.Fatalf("message missing %q:\n%s", want, data)
		}
	}
}

func TestSMTPTLSRequiredRejectsPlaintext(t *testing.T) {
	server := startFakeSMTP(t)
	sender, err := NewSMTP(Config{
		Host: "127.0.0.1", Port: server.port(),
		From: "noreply@example.test", Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}

	err = sender.Send(context.Background(), Message{
		To:      []string{"alice@example.test"},
		Subject: "Hello",
		Text:    "body",
	})
	if err == nil {
		t.Fatalf("Send succeeded without STARTTLS under the default TLS policy")
	}
	if captured := server.captured(); len(captured) != 0 {
		t.Fatalf("plaintext delivery happened despite TLSRequired: %+v", captured)
	}
}

func TestSMTPTLSOpportunisticFallsBack(t *testing.T) {
	server := startFakeSMTP(t)
	sender, err := NewSMTP(Config{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.test",
		TLS: TLSOpportunistic, Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}
	if err := sender.Send(context.Background(), Message{To: []string{"alice@example.test"}, Subject: "Hello", Text: "body"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if captured := server.captured(); len(captured) != 1 {
		t.Fatalf("captured %d messages; want 1", len(captured))
	}
}

func TestSMTPConnectionFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	sender, err := NewSMTP(Config{
		Host: "127.0.0.1", Port: port, From: "noreply@example.test",
		TLS: TLSNone, Timeout: 300 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}
	err = sender.Send(context.Background(), Message{To: []string{"alice@example.test"}, Subject: "Hello", Text: "body"})
	if err == nil {
		t.Fatalf("Send to a closed port succeeded")
	}

	// A canceled caller context fails before delivery.
	server := startFakeSMTP(t)
	sender, err = NewSMTP(Config{
		Host: "127.0.0.1", Port: server.port(), From: "noreply@example.test",
		TLS: TLSNone, Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = sender.Send(ctx, Message{To: []string{"alice@example.test"}, Subject: "Hello", Text: "body"})
	if err == nil {
		t.Fatalf("Send with a canceled context succeeded")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Send error = %v; want context.Canceled in the chain", err)
	}
	if captured := server.captured(); len(captured) != 0 {
		t.Fatalf("canceled send delivered a message")
	}
}
