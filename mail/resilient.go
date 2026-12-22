package mail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/sony/gobreaker/v2"
)

const (
	defaultBreakerWindowSize   = 10
	defaultBreakerFailureRate  = 0.5
	defaultBreakerOpenTimeout  = 60 * time.Second
	defaultBreakerHalfOpenPerm = 3
)

// BreakerConfig configures the circuit breaker around a Sender. Zero values
// select the shared defaults.
type BreakerConfig struct {
	// WindowSize is the minimum number of calls in a closed period before the
	// breaker may open. Zero selects 10.
	WindowSize uint32
	// FailureRate is the failure ratio in [0, 1] that opens the breaker once
	// WindowSize calls were made. Zero selects 0.5.
	FailureRate float64
	// OpenTimeout is how long the open state waits before permitting
	// half-open probes. Zero selects 60 seconds.
	OpenTimeout time.Duration
	// HalfOpenRequests is how many half-open calls are allowed at once. Zero
	// selects 3.
	HalfOpenRequests uint32
	// Logger receives the message logged when a call is dropped because the
	// breaker is open. Nil selects slog.Default.
	Logger *slog.Logger
}

// ResilientSender wraps a Sender with a circuit breaker. Calls rejected by an
// open breaker are logged and dropped without an error, so an SMTP outage
// cannot cascade into request failures; delivery errors that reach the sender
// are returned and counted.
type ResilientSender struct {
	next    Sender
	breaker *gobreaker.CircuitBreaker[struct{}]
	logger  *slog.Logger
}

// NewResilient validates the breaker configuration and wraps next.
func NewResilient(next Sender, config BreakerConfig) (*ResilientSender, error) {
	if next == nil {
		return nil, fmt.Errorf("%w: sender is required", ErrInvalid)
	}

	window := config.WindowSize
	if window == 0 {
		window = defaultBreakerWindowSize
	}
	failureRate := config.FailureRate
	if failureRate == 0 {
		failureRate = defaultBreakerFailureRate
	}
	if failureRate < 0 || failureRate > 1 {
		return nil, fmt.Errorf("%w: failure rate must be between 0 and 1", ErrInvalid)
	}
	openTimeout := config.OpenTimeout
	if openTimeout == 0 {
		openTimeout = defaultBreakerOpenTimeout
	}
	if openTimeout < 0 {
		return nil, fmt.Errorf("%w: open timeout must not be negative", ErrInvalid)
	}
	halfOpen := config.HalfOpenRequests
	if halfOpen == 0 {
		halfOpen = defaultBreakerHalfOpenPerm
	}
	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}

	breaker := gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
		Name:        "mail",
		MaxRequests: halfOpen,
		Timeout:     openTimeout,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.Requests >= window &&
				float64(counts.TotalFailures)/float64(counts.Requests) >= failureRate
		},
	})

	return &ResilientSender{next: next, breaker: breaker, logger: logger}, nil
}

// Send calls the wrapped sender unless the breaker is open. A rejected call is
// logged and dropped; the wrapped sender's error is returned otherwise.
func (r *ResilientSender) Send(ctx context.Context, message Message) error {
	_, err := r.breaker.Execute(func() (struct{}, error) {
		return struct{}{}, r.next.Send(ctx, message)
	})
	if errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests) {
		r.logger.Error("mail circuit breaker is open; dropping message", "recipients", len(message.To))
		return nil
	}
	return err
}
