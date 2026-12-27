//go:build !linux

package navitas

import (
	"context"
	"errors"
	"log/slog"
)

// NewBLEManager returns an unsupported stub on non-Linux hosts; use NewSimManager in -gps sim mode for macOS dev.
func NewBLEManager(_, _ string, _ *slog.Logger) Manager {
	return &stubManager{}
}

type stubManager struct{}

func (s *stubManager) Connect() error {
	return errors.New("Navitas BlueZ BLE is only available on Linux (Raspberry Pi); run in -gps sim mode to preview")
}

func (s *stubManager) Disconnect() error { return nil }
func (s *stubManager) Close() error      { return nil }

func (s *stubManager) Snapshot() Telemetry {
	return Telemetry{
		State:         StateDisconnected,
		Gear:          "N",
		StatusMessage: "Bluetooth available on Raspberry Pi",
	}
}

func (s *stubManager) Subscribe(ctx context.Context) <-chan Telemetry {
	ch := make(chan Telemetry, 1)
	ch <- s.Snapshot()
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch
}
