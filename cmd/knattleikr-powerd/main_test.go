package main

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type seqReader struct {
	mu   sync.Mutex
	vals []int
	idx  int
}

func (r *seqReader) Read(ctx context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.idx >= len(r.vals) {
		return r.vals[len(r.vals)-1], nil
	}
	v := r.vals[r.idx]
	r.idx++
	return v, nil
}

func TestMonitorDebouncesKeyBumpAndTriggersOnSustainedOff(t *testing.T) {
	// Starts OFF (unarmed), sees ON, brief 2-tick OFF bump (<debounce), returns ON, then sustained OFF.
	reader := &seqReader{
		vals: []int{0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	triggered := false
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	err := Monitor(ctx, reader, Config{
		ActiveHigh:    true,
		Debounce:      60 * time.Millisecond,
		PollInterval:  15 * time.Millisecond,
		RequireSeenOn: true,
	}, logger, func(ctx context.Context) error {
		triggered = true
		return nil
	})
	if err != nil {
		t.Fatalf("Monitor returned error: %v", err)
	}
	if !triggered {
		t.Fatal("expected Monitor to trigger shutdown after sustained key-off")
	}
	// Must have passed index 6 (the brief bump at indices 3-4 must NOT have triggered).
	reader.mu.Lock()
	reads := reader.idx
	reader.mu.Unlock()
	if reads < 9 {
		t.Fatalf("triggered too early at read %d; debounce did not ignore brief key bump", reads)
	}
}

func TestMonitorDoesNotTriggerIfNeverArmed(t *testing.T) {
	reader := &seqReader{vals: []int{0, 0, 0, 0, 0, 0}}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	triggered := false
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	_ = Monitor(ctx, reader, Config{
		ActiveHigh:    true,
		Debounce:      30 * time.Millisecond,
		PollInterval:  15 * time.Millisecond,
		RequireSeenOn: true,
	}, logger, func(ctx context.Context) error {
		triggered = true
		return nil
	})
	if triggered {
		t.Fatal("expected Monitor NOT to trigger shutdown when ignition was never seen ON")
	}
}
