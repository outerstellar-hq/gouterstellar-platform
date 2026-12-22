// Package mail sends transactional email through shared SMTP policy.
//
// It wraps github.com/wneessen/go-mail and adds the conventions applications
// share: an explicit TLS policy that requires STARTTLS by default, bounded
// recipient, subject and body limits, rejection of header-injection control
// characters, a per-message timeout, and a circuit-breaker wrapper for the
// SMTP path. Applications own message content, templates, sender addresses,
// and when to send.
package mail

import (
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrInvalid reports a configuration or message that violates the shared mail
// policy. Send wraps it for validation failures so callers can distinguish
// them from delivery failures.
var ErrInvalid = errors.New("mail: invalid configuration or message")

const (
	// DefaultPort is the SMTP submission port used when Config.Port is zero.
	DefaultPort = 587
	// DefaultTimeout bounds one delivery when Config.Timeout is zero.
	DefaultTimeout = 10 * time.Second
	// MaxRecipients is the largest To list one message may carry.
	MaxRecipients = 50
	// MaxSubjectRunes is the longest subject one message may carry.
	MaxSubjectRunes = 300
	// MaxBodyBytes is the combined UTF-8 size of the Text and HTML bodies.
	MaxBodyBytes = 1 << 20
)

// TLSMode selects the SMTP transport security policy.
type TLSMode string

const (
	// TLSRequired requires STARTTLS before the message is sent; a server that
	// does not offer STARTTLS is rejected. It is the default zero value.
	TLSRequired TLSMode = ""
	// TLSOpportunistic uses STARTTLS when the server offers it and falls back
	// to plaintext otherwise.
	TLSOpportunistic TLSMode = "opportunistic"
	// TLSNone disables TLS. Use it only for a local capture server such as
	// Mailpit or for a connection protected outside the process.
	TLSNone TLSMode = "none"
)

// Sender delivers one message. Implementations must be safe for concurrent
// use when shared between requests.
type Sender interface {
	Send(ctx context.Context, message Message) error
}

// Message is one email. At least one of Text and HTML must be set; when both
// are set the message carries them as alternative parts.
type Message struct {
	To      []string
	Subject string
	Text    string
	HTML    string
}

// Discard is a Sender that drops every message. Use it when email delivery is
// disabled.
type Discard struct{}

// Send drops the message and reports success.
func (Discard) Send(context.Context, Message) error {
	return nil
}

// normalizeMessage applies the shared message limits and trims the subject
// and recipients before the sender builds the message.
func normalizeMessage(message Message) (Message, error) {
	if len(message.To) == 0 {
		return Message{}, fmt.Errorf("%w: at least one recipient is required", ErrInvalid)
	}
	if len(message.To) > MaxRecipients {
		return Message{}, fmt.Errorf("%w: at most %d recipients are allowed", ErrInvalid, MaxRecipients)
	}

	recipients := make([]string, 0, len(message.To))
	for _, raw := range message.To {
		recipient := strings.TrimSpace(raw)
		if err := validateAddress(recipient); err != nil {
			return Message{}, fmt.Errorf("%w: recipient: %v", ErrInvalid, err)
		}
		recipients = append(recipients, recipient)
	}

	subject := strings.TrimSpace(message.Subject)
	if subject == "" {
		return Message{}, fmt.Errorf("%w: subject is required", ErrInvalid)
	}
	if containsControl(subject) {
		return Message{}, fmt.Errorf("%w: subject contains control characters", ErrInvalid)
	}
	if utf8.RuneCountInString(subject) > MaxSubjectRunes {
		return Message{}, fmt.Errorf("%w: subject exceeds %d characters", ErrInvalid, MaxSubjectRunes)
	}
	if message.Text == "" && message.HTML == "" {
		return Message{}, fmt.Errorf("%w: a text or HTML body is required", ErrInvalid)
	}
	if len(message.Text)+len(message.HTML) > MaxBodyBytes {
		return Message{}, fmt.Errorf("%w: body exceeds %d bytes", ErrInvalid, MaxBodyBytes)
	}

	return Message{
		To:      recipients,
		Subject: subject,
		Text:    message.Text,
		HTML:    message.HTML,
	}, nil
}

// validateAddress requires a parseable RFC 5322 address with a domain and no
// control characters, so a header or SMTP command cannot be injected through
// an address.
func validateAddress(value string) error {
	if value == "" {
		return errors.New("address is required")
	}
	if containsControl(value) {
		return errors.New("control character in address")
	}
	parsed, err := netmail.ParseAddress(value)
	if err != nil {
		return err
	}
	at := strings.LastIndex(parsed.Address, "@")
	if at <= 0 || at == len(parsed.Address)-1 {
		return errors.New("address must include a domain")
	}
	return nil
}

// containsControl reports whether value contains an ASCII control character,
// including CR, LF, and TAB.
func containsControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
