//go:build linux

package navitas

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	bluezDest              = "org.bluez"
	dbusObjectManagerIface = "org.freedesktop.DBus.ObjectManager"
	dbusPropertiesIface    = "org.freedesktop.DBus.Properties"
	bluezAdapterIface      = "org.bluez.Adapter1"
	bluezDeviceIface       = "org.bluez.Device1"
	bluezGattCharIface     = "org.bluez.GattCharacteristic1"
)

// BLEManager connects on-demand to a Navitas TAC2 controller via Linux BlueZ D-Bus (pure Go, CGO_ENABLED=0).
type BLEManager struct {
	targetAddr   string // optional exact MAC (e.g. "E2:51:D3:57:05:6A")
	namePrefix   string // default "TAC_"
	pollInterval time.Duration
	logger       *slog.Logger

	mu       sync.RWMutex
	snapshot Telemetry
	subs     map[chan Telemetry]struct{}
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewBLEManager creates an on-demand BlueZ BLE manager. It stays completely idle/disconnected
// until Connect() is called, and cleanly releases the BLE link when Disconnect() is called.
func NewBLEManager(targetAddr, namePrefix string, logger *slog.Logger) Manager {
	if logger == nil {
		logger = slog.Default()
	}
	if namePrefix == "" {
		namePrefix = "TAC_"
	}
	return &BLEManager{
		targetAddr:   strings.ToUpper(strings.TrimSpace(targetAddr)),
		namePrefix:   namePrefix,
		pollInterval: 250 * time.Millisecond,
		logger:       logger,
		snapshot: Telemetry{
			State:         StateDisconnected,
			Gear:          "N",
			StatusMessage: "Disconnected",
		},
		subs: make(map[chan Telemetry]struct{}),
	}
}

func (m *BLEManager) Connect() error {
	m.mu.Lock()
	if m.cancel != nil {
		m.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.snapshot = Telemetry{
		State:         StateScanning,
		Gear:          "N",
		StatusMessage: "Searching for Navitas controller…",
	}
	snap := m.snapshot
	m.mu.Unlock()
	m.broadcast(snap)

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.runLoop(ctx)
	}()
	return nil
}

func (m *BLEManager) Disconnect() error {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
		m.wg.Wait()
	}

	m.setState(StateDisconnected, "", "", "", "Disconnected")
	return nil
}

func (m *BLEManager) Close() error {
	return m.Disconnect()
}

func (m *BLEManager) Snapshot() Telemetry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot
}

func (m *BLEManager) Subscribe(ctx context.Context) <-chan Telemetry {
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

func (m *BLEManager) broadcast(snap Telemetry) {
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

func (m *BLEManager) setState(state ConnectionState, name, addr, errMsg, statusMsg string) {
	m.mu.Lock()
	m.snapshot.State = state
	if name != "" || state == StateDisconnected {
		m.snapshot.DeviceName = name
	}
	if addr != "" || state == StateDisconnected {
		m.snapshot.DeviceAddress = addr
	}
	m.snapshot.Error = errMsg
	if statusMsg != "" {
		m.snapshot.StatusMessage = statusMsg
	}
	if state == StateDisconnected {
		m.snapshot.SpeedMph = 0
		m.snapshot.RPM = 0
		m.snapshot.BatteryAmps = 0
		m.snapshot.MotorAmps = 0
		m.snapshot.PowerKW = 0
		m.snapshot.Faults = nil
	}
	snap := m.snapshot
	m.mu.Unlock()
	m.broadcast(snap)
}

func (m *BLEManager) runLoop(ctx context.Context) {
	backoff := 2 * time.Second
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return
		}
		err := m.runSession(ctx, attempt)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.logger.Warn("navitas BLE session ended", "attempt", attempt+1, "err", err)
			m.setState(StateError, "", "", err.Error(), "Reconnecting to Navitas…")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

func (m *BLEManager) runSession(ctx context.Context, attempt int) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("connect system dbus: %w", err)
	}
	defer conn.Close()

	adapterPath, err := findAdapter(conn)
	if err != nil {
		return err
	}
	ensureAdapterPowered(ctx, conn, adapterPath)

	// On retry attempts, clear any stale cached BlueZ device entry so discovery waits for a fresh advertisement.
	if attempt > 0 {
		if objs, err := getManagedObjects(conn); err == nil {
			if cachedPath, _, _, ok := m.matchDevice(objs); ok {
				removeDevice(conn, adapterPath, cachedPath)
			}
		}
	}

	m.logger.Info("scanning for Navitas BLE controller", "attempt", attempt+1, "targetAddr", m.targetAddr)
	m.setState(StateScanning, "", "", "", "Scanning for Navitas controller…")
	devPath, devName, devAddr, err := m.discoverDevice(ctx, conn, adapterPath, 15*time.Second)
	if err != nil {
		return err
	}

	// Give BlueZ + CYW43455 firmware a brief settle window after StopDiscovery before initiating LE Connect.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(250 * time.Millisecond):
	}

	if devName == "" {
		devName = devAddr
	}
	m.logger.Info("connecting to Navitas BLE device", "device", devName, "addr", devAddr)
	m.setState(StateConnecting, devName, devAddr, "", fmt.Sprintf("Connecting to %s…", devName))
	devObj := conn.Object(bluezDest, devPath)
	connectCtx, connectCancel := context.WithTimeout(ctx, 12*time.Second)
	call := devObj.CallWithContext(connectCtx, bluezDeviceIface+".Connect", 0)
	connectCancel()
	if call.Err != nil {
		removeDevice(conn, adapterPath, devPath)
		return fmt.Errorf("BLE connect %s: %w", devAddr, call.Err)
	}
	defer func() {
		// Always cleanly release the BLE link on exit so the Navitas phone app can reconnect.
		discCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = devObj.CallWithContext(discCtx, bluezDeviceIface+".Disconnect", 0).Err
		m.logger.Info("disconnected from Navitas BLE", "device", devName, "addr", devAddr)
	}()

	if err := waitServicesResolved(ctx, conn, devPath, 12*time.Second); err != nil {
		removeDevice(conn, adapterPath, devPath)
		return err
	}

	writePath, notifyPath, err := findCharacteristics(conn, devPath)
	if err != nil {
		return err
	}

	sigCh := make(chan *dbus.Signal, 32)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(notifyPath),
		dbus.WithMatchInterface(dbusPropertiesIface),
		dbus.WithMatchMember("PropertiesChanged"),
	); err != nil {
		return fmt.Errorf("subscribe notify properties: %w", err)
	}
	defer conn.RemoveMatchSignal(
		dbus.WithMatchObjectPath(notifyPath),
		dbus.WithMatchInterface(dbusPropertiesIface),
		dbus.WithMatchMember("PropertiesChanged"),
	)

	notifyObj := conn.Object(bluezDest, notifyPath)
	if call := notifyObj.CallWithContext(ctx, bluezGattCharIface+".StartNotify", 0); call.Err != nil {
		return fmt.Errorf("StartNotify FFB2: %w", call.Err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = notifyObj.CallWithContext(stopCtx, bluezGattCharIface+".StopNotify", 0).Err
	}()

	m.logger.Info("connected to Navitas TAC2", "device", devName, "addr", devAddr)
	m.setState(StateConnected, devName, devAddr, "", "Connected")

	writeObj := conn.Object(bluezDest, writePath)
	regState := NewRegisterState()
	assembler := &FrameAssembler{}

	pollOnce := func(addrs []uint16) error {
		pkt, padded, err := BuildReadPacket(addrs)
		if err != nil {
			return err
		}
		assembler.Reset()
		opts := map[string]dbus.Variant{
			"type": dbus.MakeVariant("request"),
		}
		if call := writeObj.CallWithContext(ctx, bluezGattCharIface+".WriteValue", 0, pkt, opts); call.Err != nil {
			return fmt.Errorf("WriteValue FFB1: %w", call.Err)
		}

		deadline := time.NewTimer(1500 * time.Millisecond)
		defer deadline.Stop()

		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-deadline.C:
				return errors.New("timed out waiting for FFB2 response")
			case sig, ok := <-sigCh:
				if !ok {
					return errors.New("dbus signal channel closed")
				}
				if sig.Path != notifyPath || len(sig.Body) < 2 {
					continue
				}
				changed, ok := sig.Body[1].(map[string]dbus.Variant)
				if !ok {
					continue
				}
				valVar, exists := changed["Value"]
				if !exists {
					continue
				}
				chunk, ok := valVar.Value().([]byte)
				if !ok || len(chunk) == 0 {
					continue
				}
				vals, done, err := assembler.Push(chunk)
				if err != nil {
					m.logger.Debug("navitas frame error", "err", err)
					return err
				}
				if done {
					m.mu.Lock()
					m.snapshot.State = StateConnected
					m.snapshot.DeviceName = devName
					m.snapshot.DeviceAddress = devAddr
					m.snapshot.Error = ""
					m.snapshot.UpdatedAt = time.Now().UTC()
					regState.Apply(padded, vals, &m.snapshot)
					snap := m.snapshot
					m.mu.Unlock()
					m.broadcast(snap)
					return nil
				}
			}
		}
	}

	// Fetch initial diagnostics & runtime hours once right after connect.
	_ = pollOnce(PollGroupFast)
	_ = pollOnce(PollGroupDiag)
	_ = pollOnce(PollGroupHours)

	ticker := time.NewTicker(m.pollInterval)
	defer ticker.Stop()

	tick := 0
	consecutiveErrs := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			tick++
			err := pollOnce(PollGroupFast)
			if err == nil && tick%4 == 0 {
				err = pollOnce(PollGroupDiag)
			}
			if err == nil && tick%40 == 0 {
				err = pollOnce(PollGroupHours)
			}
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				consecutiveErrs++
				if consecutiveErrs >= 5 {
					return fmt.Errorf("lost telemetry from %s: %w", devName, err)
				}
			} else {
				consecutiveErrs = 0
			}
		}
	}
}

func getManagedObjects(conn *dbus.Conn) (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, error) {
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err := conn.Object(bluezDest, "/").Call(dbusObjectManagerIface+".GetManagedObjects", 0).Store(&objs)
	return objs, err
}

func findAdapter(conn *dbus.Conn) (dbus.ObjectPath, error) {
	objs, err := getManagedObjects(conn)
	if err != nil {
		return "", fmt.Errorf("bluez GetManagedObjects: %w", err)
	}
	for path, ifaces := range objs {
		if _, ok := ifaces[bluezAdapterIface]; ok {
			return path, nil
		}
	}
	return "", errors.New("no Bluetooth adapter found (hci0)")
}

func ensureAdapterPowered(ctx context.Context, conn *dbus.Conn, adapterPath dbus.ObjectPath) {
	adapter := conn.Object(bluezDest, adapterPath)
	var v dbus.Variant
	if err := adapter.CallWithContext(ctx, dbusPropertiesIface+".Get", 0, bluezAdapterIface, "Powered").Store(&v); err == nil {
		if powered, ok := v.Value().(bool); ok && powered {
			return
		}
	}
	_ = adapter.CallWithContext(ctx, dbusPropertiesIface+".Set", 0, bluezAdapterIface, "Powered", dbus.MakeVariant(true)).Err
}

func removeDevice(conn *dbus.Conn, adapterPath, devPath dbus.ObjectPath) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = conn.Object(bluezDest, adapterPath).CallWithContext(ctx, bluezAdapterIface+".RemoveDevice", 0, devPath).Err
}

func (m *BLEManager) matchDevice(objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant) (dbus.ObjectPath, string, string, bool) {
	for path, ifaces := range objs {
		props, ok := ifaces[bluezDeviceIface]
		if !ok {
			continue
		}
		addr := strings.ToUpper(variantString(props["Address"]))
		name := variantString(props["Name"])
		if name == "" {
			name = variantString(props["Alias"])
		}
		if m.targetAddr != "" {
			if addr == m.targetAddr {
				return path, name, addr, true
			}
			continue
		}
		if strings.HasPrefix(strings.ToUpper(name), strings.ToUpper(m.namePrefix)) {
			return path, name, addr, true
		}
		if variantStringSliceContainsFold(props["UUIDs"], ServiceUUID) {
			return path, name, addr, true
		}
	}
	return "", "", "", false
}

func variantStringSliceContainsFold(v dbus.Variant, want string) bool {
	list, ok := v.Value().([]string)
	if !ok {
		return false
	}
	for _, item := range list {
		if strings.EqualFold(item, want) {
			return true
		}
	}
	return false
}

func (m *BLEManager) discoverDevice(ctx context.Context, conn *dbus.Conn, adapterPath dbus.ObjectPath, timeout time.Duration) (dbus.ObjectPath, string, string, error) {
	adapter := conn.Object(bluezDest, adapterPath)
	_ = adapter.CallWithContext(ctx, bluezAdapterIface+".SetDiscoveryFilter", 0, map[string]dbus.Variant{
		"Transport": dbus.MakeVariant("le"),
	})
	if call := adapter.CallWithContext(ctx, bluezAdapterIface+".StartDiscovery", 0); call.Err != nil {
		// Ignore "InProgress" if another discovery was already running.
		if !strings.Contains(call.Err.Error(), "InProgress") {
			return "", "", "", fmt.Errorf("StartDiscovery: %w", call.Err)
		}
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = adapter.CallWithContext(stopCtx, bluezAdapterIface+".StopDiscovery", 0).Err
	}()

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := time.NewTicker(400 * time.Millisecond)
	defer poll.Stop()

	for {
		objs, err := getManagedObjects(conn)
		if err == nil {
			if p, name, addr, ok := m.matchDevice(objs); ok {
				return p, name, addr, nil
			}
		}
		select {
		case <-ctx.Done():
			return "", "", "", ctx.Err()
		case <-deadline.C:
			return "", "", "", errors.New("Navitas controller not found (is cart key ON and phone app closed?)")
		case <-poll.C:
		}
	}
}

func waitServicesResolved(ctx context.Context, conn *dbus.Conn, devPath dbus.ObjectPath, timeout time.Duration) error {
	devObj := conn.Object(bluezDest, devPath)
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := time.NewTicker(200 * time.Millisecond)
	defer poll.Stop()

	for {
		var v dbus.Variant
		if err := devObj.CallWithContext(ctx, dbusPropertiesIface+".Get", 0, bluezDeviceIface, "ServicesResolved").Store(&v); err == nil {
			if resolved, ok := v.Value().(bool); ok && resolved {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("timed out waiting for Navitas GATT services")
		case <-poll.C:
		}
	}
}

func findCharacteristics(conn *dbus.Conn, devPath dbus.ObjectPath) (writePath, notifyPath dbus.ObjectPath, err error) {
	objs, err := getManagedObjects(conn)
	if err != nil {
		return "", "", err
	}
	prefix := string(devPath) + "/"
	for path, ifaces := range objs {
		if !strings.HasPrefix(string(path), prefix) {
			continue
		}
		props, ok := ifaces[bluezGattCharIface]
		if !ok {
			continue
		}
		uuid := strings.ToLower(variantString(props["UUID"]))
		switch uuid {
		case WriteCharUUID:
			writePath = path
		case NotifyCharUUID:
			notifyPath = path
		}
	}
	if writePath == "" || notifyPath == "" {
		return "", "", errors.New("Navitas FFB1/FFB2 GATT characteristics not found")
	}
	return writePath, notifyPath, nil
}

func variantString(v dbus.Variant) string {
	s, _ := v.Value().(string)
	return s
}
