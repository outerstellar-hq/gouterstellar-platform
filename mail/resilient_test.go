package mail

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type scriptedSender struct {
	mu    sync.Mutex
	errs  []error
	calls int
}

func (s *scriptedSender) Send(context.Context, Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if len(s.errs) == 0 {
		return nil
	}
	err := s.errs[0]
	s.errs = s.errs[1:]
	return err
}

func (s *scriptedSender) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestNewResilientValidation(t *testing.T) {
	if _, err := NewResilient(nil, BreakerConfig{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil sender error = %v; want ErrInvalid", err)
	}
	sender := &scriptedSender{}
	if _, err := NewResilient(sender, BreakerConfig{FailureRate: 1.5}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("failure rate error = %v; want ErrInvalid", err)
	}
	if _, err := NewResilient(sender, BreakerConfig{OpenTimeout: -time.Second}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative timeout error = %v; want ErrInvalid", err)
	}
	if _, err := NewResilient(sender, BreakerConfig{}); err != nil {
		t.Fatalf("default config: %v", err)
	}
}

func TestResilientOpensDropsAndRecovers(t *testing.T) {
	boom := errors.New("smtp down")
	next := &scriptedSender{errs: []error{boom, boom}}
	resilient, err := NewResilient(next, BreakerConfig{
		WindowSize: 2, FailureRate: 0.5, OpenTimeout: 40 * time.Millisecond,
		HalfOpenRequests: 1, Logger: discardLogger(),
	})
	if err != nil {
		t.Fatalf("NewResilient: %v", err)
	}
	message := Message{To: []string{"alice@example.test"}, Subject: "Hi", Text: "body"}

	for i := 0; i < 2; i++ {
		if err := resilient.Send(context.Background(), message); !errors.Is(err, boom) {
			t.Fatalf("call %d error = %v; want boom", i, err)
		}
	}
	if next.callCount() != 2 {
		t.Fatalf("calls = %d; want 2", next.callCount())
	}

	// The breaker is open: the call is dropped without reaching the sender.
	if err := resilient.Send(context.Background(), message); err != nil {
		t.Fatalf("open breaker returned %v; want nil", err)
	}
	if next.callCount() != 2 {
		t.Fatalf("calls while open = %d; want 2", next.callCount())
	}

	// After the open timeout one half-open probe succeeds and closes the breaker.
	time.Sleep(50 * time.Millisecond)
	if err := resilient.Send(context.Background(), message); err != nil {
		t.Fatalf("half-open probe returned %v", err)
	}
	if next.callCount() != 3 {
		t.Fatalf("calls after probe = %d; want 3", next.callCount())
	}
	if err := resilient.Send(context.Background(), message); err != nil {
		t.Fatalf("closed breaker returned %v", err)
	}
	if next.callCount() != 4 {
		t.Fatalf("calls after recovery = %d; want 4", next.callCount())
	}
}

func TestResilientHalfOpenFailureReopens(t *testing.T) {
	boom := errors.New("smtp down")
	next := &scriptedSender{errs: []error{boom, boom, boom}}
	resilient, err := NewResilient(next, BreakerConfig{
		WindowSize: 2, FailureRate: 0.5, OpenTimeout: 40 * time.Millisecond,
		HalfOpenRequests: 1, Logger: discardLogger(),
	})
	if err != nil {
		t.Fatalf("NewResilient: %v", err)
	}
	message := Message{To: []string{"alice@example.test"}, Subject: "Hi", Text: "body"}
	for i := 0; i < 2; i++ {
		_ = resilient.Send(context.Background(), message)
	}
	time.Sleep(50 * time.Millisecond)
	if err := resilient.Send(context.Background(), message); !errors.Is(err, boom) {
		t.Fatalf("half-open failure = %v; want boom returned", err)
	}
	// The failed probe reopened the breaker, so the next call is dropped.
	if err := resilient.Send(context.Background(), message); err != nil {
		t.Fatalf("call after reopened breaker = %v; want nil", err)
	}
	if next.callCount() != 3 {
		t.Fatalf("calls = %d; want 3", next.callCount())
	}
}
