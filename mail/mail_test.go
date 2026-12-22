package mail

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNewSMTPDefaultsAndValidation(t *testing.T) {
	sender, err := NewSMTP(Config{Host: " smtp.example.test ", From: " noreply@example.test "})
	if err != nil {
		t.Fatalf("NewSMTP defaults: %v", err)
	}
	if sender.client.ServerAddr() != "smtp.example.test:587" {
		t.Fatalf("default server address = %q", sender.client.ServerAddr())
	}
	if sender.timeout != DefaultTimeout || sender.from != "noreply@example.test" {
		t.Fatalf("defaults: timeout=%v from=%q", sender.timeout, sender.from)
	}

	custom, err := NewSMTP(Config{
		Host: "smtp.example.test", Port: 2525,
		Username: "user", Password: "secret",
		From: "MirrorlessDB <noreply@example.test>",
		TLS:  TLSOpportunistic, Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP custom: %v", err)
	}
	if custom.client.ServerAddr() != "smtp.example.test:2525" || custom.timeout != 2*time.Second {
		t.Fatalf("custom: addr=%q timeout=%v", custom.client.ServerAddr(), custom.timeout)
	}

	invalid := map[string]Config{
		"missing host":          {From: "noreply@example.test"},
		"host with space":       {Host: "smtp example.test", From: "noreply@example.test"},
		"host with slash":       {Host: "smtp.example.test/path", From: "noreply@example.test"},
		"port too large":        {Host: "smtp.example.test", Port: 70000, From: "noreply@example.test"},
		"negative port":         {Host: "smtp.example.test", Port: -1, From: "noreply@example.test"},
		"missing from":          {Host: "smtp.example.test"},
		"invalid from":          {Host: "smtp.example.test", From: "not an address"},
		"from without domain":   {Host: "smtp.example.test", From: "noreply"},
		"from header injection": {Host: "smtp.example.test", From: "noreply@example.test\r\nBcc: x@example.test"},
		"password no user":      {Host: "smtp.example.test", From: "noreply@example.test", Password: "secret"},
		"unknown tls":           {Host: "smtp.example.test", From: "noreply@example.test", TLS: TLSMode("maybe")},
		"negative timeout":      {Host: "smtp.example.test", From: "noreply@example.test", Timeout: -time.Second},
	}
	for name, config := range invalid {
		t.Run(name, func(t *testing.T) {
			if _, err := NewSMTP(config); !errors.Is(err, ErrInvalid) {
				t.Fatalf("NewSMTP error = %v; want ErrInvalid", err)
			}
		})
	}
}

func TestMessageValidation(t *testing.T) {
	sender, err := NewSMTP(Config{
		Host: "smtp.example.test", From: "noreply@example.test",
		Timeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}

	tooMany := make([]string, MaxRecipients+1)
	for i := range tooMany {
		tooMany[i] = "user@example.test"
	}

	invalid := map[string]Message{
		"no recipients":       {Subject: "Hi", Text: "body"},
		"too many recipients": {To: tooMany, Subject: "Hi", Text: "body"},
		"empty recipient":     {To: []string{"   "}, Subject: "Hi", Text: "body"},
		"bad recipient":       {To: []string{"not an address"}, Subject: "Hi", Text: "body"},
		"recipient injection": {To: []string{"alice@example.test\r\nBcc: x@example.test"}, Subject: "Hi", Text: "body"},
		"recipient no domain": {To: []string{"alice"}, Subject: "Hi", Text: "body"},
		"empty subject":       {To: []string{"alice@example.test"}, Subject: "   ", Text: "body"},
		"subject injection":   {To: []string{"alice@example.test"}, Subject: "Hi\r\nBcc: x@example.test", Text: "body"},
		"long subject":        {To: []string{"alice@example.test"}, Subject: strings.Repeat("s", MaxSubjectRunes+1), Text: "body"},
		"no body":             {To: []string{"alice@example.test"}, Subject: "Hi"},
		"oversized body":      {To: []string{"alice@example.test"}, Subject: "Hi", HTML: strings.Repeat("a", MaxBodyBytes+1)},
	}
	for name, message := range invalid {
		t.Run(name, func(t *testing.T) {
			if err := sender.Send(context.Background(), message); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Send error = %v; want ErrInvalid", err)
			}
		})
	}
}

func TestNormalizeMessageTrims(t *testing.T) {
	normalized, err := normalizeMessage(Message{
		To:      []string{" Alice <alice@example.test> "},
		Subject: "  Reset your password  ",
		Text:    "body",
	})
	if err != nil {
		t.Fatalf("normalizeMessage: %v", err)
	}
	if normalized.To[0] != "Alice <alice@example.test>" || normalized.Subject != "Reset your password" {
		t.Fatalf("normalized = %+v", normalized)
	}
}

func TestDiscardSender(t *testing.T) {
	if err := (Discard{}).Send(context.Background(), Message{}); err != nil {
		t.Fatalf("Discard.Send = %v; want nil", err)
	}
}
