package navitas

import (
	"context"
	"math"
	"sync"
	"time"
)

// Manager controls the on-demand Bluetooth connection to a Navitas TAC2 controller.
// It stays disconnected by default (during Golf mode) and only connects while Connect() is active.
type Manager interface {
	Connect() error
	Disconnect() error
	Snapshot() Telemetry
	Subscribe(ctx context.Context) <-chan Telemetry
	Close() error
}

// SimManager provides a realistic simulated Navitas TAC2 dashboard for local macOS development.
type SimManager struct {
	mu       sync.RWMutex
	snapshot Telemetry
	subs     map[chan Telemetry]struct{}
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func NewSimManager() *SimManager {
	return &SimManager{
		snapshot: Telemetry{
			State:         StateDisconnected,
			Simulated:     true,
			Gear:          "N",
			StatusMessage: "Disconnected",
		},
		subs: make(map[chan Telemetry]struct{}),
	}
}

func (m *SimManager) Connect() error {
	m.mu.Lock()
	if m.cancel != nil {
		m.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.snapshot = Telemetry{
		State:           StateConnected,
		DeviceName:      "TAC_0850500045 (SIM)",
		DeviceAddress:   "E2:51:D3:57:05:6A",
		Simulated:       true,
		UpdatedAt:       time.Now().UTC(),
		SpeedMph:        0,
		RPM:             0,
		SOCPercent:      78,
		BatteryVolts:    52.4,
		BatteryAmps:     0.2,
		MotorAmps:       0,
		PowerKW:         0,
		ControllerTempC: 24.5,
		MotorTempC:      28.0,
		Gear:            "N",
		OdometerMiles:   877.3,
		RuntimeHours:    65.9,
		FirmwareRev:     "5.200",
		StatusMessage:   "Select forward or reverse",
	}
	snap := m.snapshot
	m.mu.Unlock()
	m.broadcast(snap)

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
		start := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				t := now.Sub(start).Seconds()
				// Gentle cruise animation between 0 and ~20 MPH so gauges can be previewed cleanly on Mac.
				wave := (math.Sin(t*0.45-math.Pi/2) + 1) * 0.5 // 0..1
				mph := round1(wave * 20.5)
				rpm := int(math.Round(mph * 145))
				volts := round2(52.4 - wave*1.1)
				amps := round1(wave * 95.0)
				kw := round1((volts * amps) / 1000.0)
				gear := "N"
				status := "Select forward or reverse"
				if mph >= 0.4 {
					gear = "D"
					status = "Ready to drive"
				}

				m.mu.Lock()
				m.snapshot.UpdatedAt = now.UTC()
				m.snapshot.SpeedMph = mph
				m.snapshot.RPM = rpm
				m.snapshot.BatteryVolts = volts
				m.snapshot.BatteryAmps = amps
				m.snapshot.MotorAmps = round1(amps * 1.35)
				m.snapshot.PowerKW = kw
				m.snapshot.ControllerTempC = round1(24.5 + wave*6.0)
				m.snapshot.MotorTempC = round1(28.0 + wave*9.5)
				m.snapshot.Gear = gear
				m.snapshot.StatusMessage = status
				snap := m.snapshot
				m.mu.Unlock()
				m.broadcast(snap)
			}
		}
	}()
	return nil
}

func (m *SimManager) Disconnect() error {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
		m.wg.Wait()
	}

	m.mu.Lock()
	m.snapshot = Telemetry{
		State:         StateDisconnected,
		Simulated:     true,
		Gear:          "N",
		StatusMessage: "Disconnected",
	}
	snap := m.snapshot
	m.mu.Unlock()
	m.broadcast(snap)
	return nil
}

func (m *SimManager) Close() error {
	return m.Disconnect()
}

func (m *SimManager) Snapshot() Telemetry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot
}

func (m *SimManager) Subscribe(ctx context.Context) <-chan Telemetry {
	ch := make(chan Telemetry, 8)
	m.mu.Lock()
	m.subs[ch] = struct{}{}
	initial := m.snapshot
	m.mu.Unlock()

	select {
	case ch <- initial:
	default:
	}

	go func() {
		<-ctx.Done()
		m.mu.Lock()
		delete(m.subs, ch)
		m.mu.Unlock()
		close(ch)
	}()
	return ch
}

func (m *SimManager) broadcast(snap Telemetry) {
	m.mu.RLock()
	targets := make([]chan Telemetry, 0, len(m.subs))
	for ch := range m.subs {
		targets = append(targets, ch)
	}
	m.mu.RUnlock()

	for _, ch := range targets {
		select {
		case ch <- snap:
		default:
		}
	}
}
