package session

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/samosvalishe/free-turn-proxy/internal/logx"
	"github.com/samosvalishe/free-turn-proxy/internal/provider"
)

func TestRelayLoopRetriesTransientFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		deps: Deps{Logger: logx.Nop()},
		reconnectCh: make(chan struct{}, 1),
	}
	var attempts atomic.Int32
	err := s.relayLoop(ctx, func(context.Context) error {
		n := attempts.Add(1)
		if n == 1 {
			return errors.New("temporary network failure")
		}
		cancel()
		return nil
	})
	if err != nil { t.Fatalf("relayLoop() error = %v", err) }
	if got := attempts.Load(); got != 2 {
		t.Fatalf("attempts = %d, want 2", got)
	}
}

func TestRelayLoopDoesNotRetryFatalProviderFailure(t *testing.T) {
	s := &Session{
		deps: Deps{Logger: logx.Nop()},
		reconnectCh: make(chan struct{}, 1),
	}
	var attempts atomic.Int32
	err := s.relayLoop(context.Background(), func(context.Context) error {
		attempts.Add(1)
		return errors.Join(provider.ErrFatalNoStreams, errors.New("no streams"))
	})
	if err == nil { t.Fatal("expected fatal error") }
	if attempts.Load() != 1 { t.Fatalf("attempts = %d, want 1", attempts.Load()) }
}

func TestReconnectBackoffIsBounded(t *testing.T) {
	delay := reconnectInitialDelay
	for i := 0; i < 20; i++ {
		if delay > reconnectMaxDelay { t.Fatalf("delay exceeded max: %s", delay) }
		if delay < reconnectMaxDelay {
			delay *= 2
			if delay > reconnectMaxDelay { delay = reconnectMaxDelay }
		}
	}
	if delay != reconnectMaxDelay { t.Fatalf("final delay = %s, want %s", delay, reconnectMaxDelay) }
}
