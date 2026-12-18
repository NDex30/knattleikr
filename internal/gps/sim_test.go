package gps

import (
	"context"
	"math"
	"testing"
	"time"
)

func TestSimProviderBroadcastAndBearing(t *testing.T) {
	sim := NewSimProvider(30.0, -97.0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch := sim.Subscribe(ctx)

	select {
	case initial := <-ch:
		if initial.Lat != 30.0 || initial.Lon != -97.0 {
			t.Fatalf("unexpected initial fix: %+v", initial)
		}
		if !initial.Simulated {
			t.Fatalf("expected Simulated=true")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial fix")
	}

	// Moving due north should derive a ~0° heading automatically.
	sim.SetFix(30.001, -97.0, nil, 3.5)
	select {
	case moved := <-ch:
		if moved.Lat != 30.001 || moved.Lon != -97.0 {
			t.Fatalf("unexpected updated fix: %+v", moved)
		}
		if moved.HeadingDeg > 1.0 && moved.HeadingDeg < 359.0 {
			t.Fatalf("expected ~0° heading moving north, got %.2f°", moved.HeadingDeg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for broadcast after SetFix")
	}

	// Moving due east should derive a ~90° heading automatically.
	sim.SetFix(30.001, -96.999, nil, 3.5)
	select {
	case moved := <-ch:
		if math.Abs(moved.HeadingDeg-90.0) > 1.0 {
			t.Fatalf("expected ~90° heading moving east, got %.2f°", moved.HeadingDeg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for eastbound broadcast")
	}

	// Cancelling context must close the subscriber channel cleanly.
	cancel()
	deadline := time.After(time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("subscriber channel did not close after context cancellation")
		}
	}
}
