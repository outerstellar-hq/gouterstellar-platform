package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	gomail "github.com/wneessen/go-mail"
)

// Config is the SMTP connection and sender configuration. An empty Host means
// no SMTP sender exists; consumers that want delivery disabled use [Discard]
// instead of constructing an SMTPSender.
type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	// From is the sender address, optionally with a display name. It is used
	// for the From header and the SMTP envelope.
	From string
	// TLS defaults to [TLSRequired] when empty.
	TLS TLSMode
	// Timeout bounds one delivery attempt; zero selects DefaultTimeout.
	Timeout time.Duration
}

// SMTPSender delivers messages through one SMTP server using go-mail.
type SMTPSender struct {
	client  *gomail.Client
	from    string
	timeout time.Duration
}

// NewSMTP validates the configuration and builds an SMTP sender. It does not
// connect to the server until Send is called.
func NewSMTP(config Config) (*SMTPSender, error) {
	normalized, err := config.normalize()
	if err != nil {
		return nil, err
	}

	options := []gomail.Option{
		gomail.WithTLSPolicy(tlsPolicy(normalized.TLS)),
		gomail.WithPort(normalized.Port),
		gomail.WithTimeout(normalized.Timeout),
	}
	if normalized.Username != "" {
		options = append(options,
			gomail.WithUsername(normalized.Username),
			gomail.WithPassword(normalized.Password),
			gomail.WithOpportunisticSMTPAuth(gomail.SMTPAuthPlain, gomail.SMTPAuthLogin),
		)
	}

	client, err := gomail.NewClient(normalized.Host, options...)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return &SMTPSender{client: client, from: normalized.From, timeout: normalized.Timeout}, nil
}

// normalize applies the shared configuration defaults and rejects unsafe or
// incomplete values.
func (c Config) normalize() (Config, error) {
	host := strings.TrimSpace(c.Host)
	if validateHost(host) != nil {
		return Config{}, fmt.Errorf("%w: host is required and must not contain spaces, control characters, '/', or '@'", ErrInvalid)
	}

	port := c.Port
	if port == 0 {
		port = DefaultPort
	}
	if port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("%w: port must be between 1 and 65535", ErrInvalid)
	}

	from := strings.TrimSpace(c.From)
	if err := validateAddress(from); err != nil {
		return Config{}, fmt.Errorf("%w: sender: %v", ErrInvalid, err)
	}

	username := strings.TrimSpace(c.Username)
	if username == "" && c.Password != "" {
		return Config{}, fmt.Errorf("%w: password requires a username", ErrInvalid)
	}

	switch c.TLS {
	case TLSRequired, TLSOpportunistic, TLSNone:
	default:
		return Config{}, fmt.Errorf("%w: unknown TLS mode %q", ErrInvalid, c.TLS)
	}

	timeout := c.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	if timeout < 0 {
		return Config{}, fmt.Errorf("%w: timeout must not be negative", ErrInvalid)
	}

	return Config{
		Host:     host,
		Port:     port,
		Username: username,
		Password: c.Password,
		From:     from,
		TLS:      c.TLS,
		Timeout:  timeout,
	}, nil
}

func validateHost(host string) error {
	if host == "" {
		return errors.New("host is required")
	}
	if strings.ContainsFunc(host, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '/' || r == '@'
	}) {
		return errors.New("host contains invalid characters")
	}
	return nil
}

func tlsPolicy(mode TLSMode) gomail.TLSPolicy {
	switch mode {
	case TLSOpportunistic:
		return gomail.TLSOpportunistic
	case TLSNone:
		return gomail.NoTLS
	default:
		return gomail.TLSMandatory
	}
}

// Send validates the message against the shared limits and delivers it. The
// call is bounded by the smaller of the caller's context deadline and the
// configured timeout.
func (s *SMTPSender) Send(ctx context.Context, message Message) error {
	normalized, err := normalizeMessage(message)
	if err != nil {
		return err
	}

	msg := gomail.NewMsg()
	if err := msg.From(s.from); err != nil {
		return fmt.Errorf("%w: sender: %v", ErrInvalid, err)
	}
	for _, recipient := range normalized.To {
		if err := msg.AddTo(recipient); err != nil {
			return fmt.Errorf("%w: recipient: %v", ErrInvalid, err)
		}
	}
	msg.Subject(normalized.Subject)
	switch {
	case normalized.Text != "" && normalized.HTML != "":
		msg.SetBodyString(gomail.TypeTextPlain, normalized.Text)
		msg.AddAlternativeString(gomail.TypeTextHTML, normalized.HTML)
	case normalized.Text != "":
		msg.SetBodyString(gomail.TypeTextPlain, normalized.Text)
	default:
		msg.SetBodyString(gomail.TypeTextHTML, normalized.HTML)
	}

	sendCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := s.client.DialAndSendWithContext(sendCtx, msg); err != nil {
		return fmt.Errorf("mail: send message: %w", err)
	}
	return nil
}
