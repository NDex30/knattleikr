package navitas

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

// Navitas TAC2 BLE transparent UART service & characteristic UUIDs (FFB0 profile).
const (
	ServiceUUID    = "0000ffb0-0000-1000-8000-00805f9b34fb"
	WriteCharUUID  = "0000ffb1-0000-1000-8000-00805f9b34fb"
	NotifyCharUUID = "0000ffb2-0000-1000-8000-00805f9b34fb"
)

// Navitas TAC2 read-only register addresses (verified against TACDictionary).
const (
	RegControllerTempC  uint16 = 0   // PBTEMPC (int16 / 16.0 °C)
	RegBatteryVolts     uint16 = 1   // VBATVDC (uint16 / 128.0 V)
	RegBatteryAmps      uint16 = 2   // IBATADC (int16 / 16.0 A)
	RegSoftwareRevision uint16 = 32  // SOFTWAREREVISION (uint16 / 1000.0)
	RegMotorTempC       uint16 = 37  // MTTEMPC (int16 °C)
	RegRotorRPM         uint16 = 38  // ROTORRPM (int16 RPM)
	RegSOC              uint16 = 87  // Soc_puq24 (uint16 / 256.0 %)
	RegMotorAmps        uint16 = 147 // VECTORCURRENT (int16 / 16.0 A)
	RegFaultGroup1      uint16 = 159 // GROUPONEFAULTS
	RegFaultGroup2      uint16 = 160 // GROUPTWOFAULTS
	RegFaultGroup3      uint16 = 161 // GROUPTHREEFAULTS
	RegFaultGroup4      uint16 = 162 // GROUPFOURFAULTS
	RegVehicleLocked    uint16 = 164 // VEHICLELOCKED
	RegSwitchBits       uint16 = 200 // SWITCHBITS
	RegSpeedMphX10      uint16 = 208 // MilesOrKmPerHourX10_q0 (uint16 / 10.0 MPH)
	RegOdometerLow      uint16 = 209 // OdometerX100Miles_q0Low
	RegOdometerHigh     uint16 = 210 // OdometerX100Miles_q0High
	RegTotalHoursX10    uint16 = 293 // TotalVehicleHours_6minPerBit (uint16 / 10.0 H)
)

// SWITCHBITS bit positions (register 200).
const (
	SwitchBitCharger uint16 = 1 << 0
	SwitchBitForward uint16 = 1 << 1
	SwitchBitReverse uint16 = 1 << 2
	SwitchBitKey     uint16 = 1 << 4
	SwitchBitFoot    uint16 = 1 << 5
	SwitchBitTow     uint16 = 1 << 6
	SwitchBitBrake   uint16 = 1 << 8
)

// PollGroups defines strictly read-only register batches sized to fit in a single 20-byte BLE write.
var (
	PollGroupFast = []uint16{
		RegControllerTempC,
		RegBatteryVolts,
		RegBatteryAmps,
		RegMotorTempC,
		RegRotorRPM,
		RegSOC,
		RegSwitchBits,
		RegSpeedMphX10,
		RegOdometerLow,
		RegOdometerHigh,
	}
	PollGroupDiag = []uint16{
		RegSoftwareRevision,
		RegMotorAmps,
		RegFaultGroup1,
		RegFaultGroup2,
		RegFaultGroup3,
		RegFaultGroup4,
		RegVehicleLocked,
	}
	PollGroupHours = []uint16{
		RegTotalHoursX10,
	}
)

// ConnectionState describes the on-demand BLE connection lifecycle.
type ConnectionState string

const (
	StateDisconnected ConnectionState = "disconnected"
	StateScanning     ConnectionState = "scanning"
	StateConnecting   ConnectionState = "connecting"
	StateConnected    ConnectionState = "connected"
	StateError        ConnectionState = "error"
)

// Telemetry holds the latest decoded Navitas TAC2 dashboard values.
type Telemetry struct {
	State           ConnectionState `json:"state"`
	DeviceName      string          `json:"deviceName,omitempty"`
	DeviceAddress   string          `json:"deviceAddress,omitempty"`
	Error           string          `json:"error,omitempty"`
	Simulated       bool            `json:"simulated,omitempty"`
	UpdatedAt       time.Time       `json:"updatedAt,omitempty"`
	SpeedMph        float64         `json:"speedMph"`
	RPM             int             `json:"rpm"`
	SOCPercent      int             `json:"socPercent"`
	BatteryVolts    float64         `json:"batteryVolts"`
	BatteryAmps     float64         `json:"batteryAmps"`
	MotorAmps       float64         `json:"motorAmps"`
	PowerKW         float64         `json:"powerKw"`
	ControllerTempC float64         `json:"controllerTempC"`
	MotorTempC      float64         `json:"motorTempC"`
	Gear            string          `json:"gear"` // "P", "R", "N", "D"
	Locked          bool            `json:"locked"`
	OdometerMiles   float64         `json:"odometerMiles"`
	RuntimeHours    float64         `json:"runtimeHours"`
	FirmwareRev     string          `json:"firmwareRev,omitempty"`
	StatusMessage   string          `json:"statusMessage"`
	Faults          []string        `json:"faults,omitempty"`
}

// Fletcher16 computes the exact Navitas Modbus 2-byte Fletcher-16 checksum (initialized to 0xFF, 0xFF).
func Fletcher16(buf []byte) (byte, byte) {
	var sum1, sum2 uint16 = 0xff, 0xff
	i := 0
	rem := len(buf)
	for rem > 0 {
		tlen := rem
		if tlen > 21 {
			tlen = 21
		}
		rem -= tlen
		for ; tlen > 0; tlen-- {
			sum1 += uint16(buf[i])
			sum2 += sum1
			i++
		}
		sum1 = (sum1 & 0xff) + (sum1 >> 8)
		sum2 = (sum2 & 0xff) + (sum2 >> 8)
	}
	sum1 = (sum1 & 0xff) + (sum1 >> 8)
	sum2 = (sum2 & 0xff) + (sum2 >> 8)
	return byte(sum1 & 0xff), byte(sum2 & 0xff)
}

// BuildReadPacket encodes a strictly read-only Navitas Modbus request frame for a group of registers
// residing in the same 256-register bank (0..255 -> 0x20, 256..511 -> 0x23, 512..767 -> 0x26).
// Returns both the wire frame and the padded address list (odd lengths duplicate the last address per TAC2 quirk).
func BuildReadPacket(addrs []uint16) ([]byte, []uint16, error) {
	if len(addrs) == 0 {
		return nil, nil, errors.New("at least one register address required")
	}

	bank := addrs[0] / 256
	var cmd byte
	switch bank {
	case 0:
		cmd = 0x20
	case 1:
		cmd = 0x23
	case 2:
		cmd = 0x26
	default:
		return nil, nil, fmt.Errorf("unsupported register bank for address %d", addrs[0])
	}

	padded := make([]uint16, len(addrs), len(addrs)+1)
	copy(padded, addrs)
	if len(padded)%2 == 1 {
		padded = append(padded, padded[len(padded)-1])
	}

	pkt := make([]byte, 0, 10+len(padded))
	pkt = append(pkt, 0x02, 'T', 'A', 'C', 0x00, cmd, byte(len(padded)))
	for _, a := range padded {
		if a/256 != bank {
			return nil, nil, fmt.Errorf("mixed register banks in single read (%d vs bank %d)", a, bank)
		}
		pkt = append(pkt, byte(a-bank*256))
	}
	c0, c1 := Fletcher16(pkt)
	pkt = append(pkt, c0, c1, 0x03)
	return pkt, padded, nil
}

// FrameAssembler reassembles chunked BLE notifications into validated Navitas Modbus response frames.
type FrameAssembler struct {
	buf []byte
}

// Reset clears any partial buffered bytes.
func (f *FrameAssembler) Reset() {
	f.buf = f.buf[:0]
}

// Push appends a BLE notification chunk and returns the decoded 16-bit big-endian register values
// once a complete, checksum-valid response frame is assembled.
func (f *FrameAssembler) Push(chunk []byte) ([]uint16, bool, error) {
	if len(chunk) == 0 {
		return nil, false, nil
	}
	f.buf = append(f.buf, chunk...)
	if len(f.buf) > 256 {
		f.Reset()
		return nil, false, errors.New("navitas rx buffer overflow")
	}

	// Sync to STX (0x02) followed by 'T'.
	if f.buf[0] != 0x02 {
		synced := false
		for i := 0; i+1 < len(f.buf); i++ {
			if f.buf[i] == 0x02 && f.buf[i+1] == 'T' {
				f.buf = append(f.buf[:0], f.buf[i:]...)
				synced = true
				break
			}
		}
		if !synced {
			f.Reset()
			return nil, false, nil
		}
	}

	if len(f.buf) < 7 {
		return nil, false, nil
	}

	expected := int(f.buf[6]) + 10
	if len(f.buf) < expected {
		return nil, false, nil
	}

	frame := make([]byte, expected)
	copy(frame, f.buf[:expected])
	if len(f.buf) > expected {
		f.buf = append(f.buf[:0], f.buf[expected:]...)
	} else {
		f.Reset()
	}

	if frame[expected-1] != 0x03 {
		return nil, false, fmt.Errorf("invalid ETX byte 0x%02x", frame[expected-1])
	}
	c0, c1 := Fletcher16(frame[:expected-3])
	if frame[expected-3] != c0 || frame[expected-2] != c1 {
		return nil, false, fmt.Errorf("checksum mismatch: got %02x %02x, want %02x %02x",
			frame[expected-3], frame[expected-2], c0, c1)
	}
	if frame[4]&0x80 != 0 {
		return nil, false, fmt.Errorf("controller reported framing error (status=0x%02x)", frame[4])
	}

	dataBytes := frame[7 : expected-3]
	if len(dataBytes)%2 != 0 {
		return nil, false, fmt.Errorf("odd response data length %d", len(dataBytes))
	}
	vals := make([]uint16, len(dataBytes)/2)
	for i := range vals {
		vals[i] = binary.BigEndian.Uint16(dataBytes[i*2 : i*2+2])
	}
	return vals, true, nil
}

// RegisterState tracks raw register values so multi-register fields (odometer, faults) stay consistent across polls.
type RegisterState struct {
	raw map[uint16]uint16
}

func NewRegisterState() *RegisterState {
	return &RegisterState{raw: make(map[uint16]uint16, 24)}
}

// Apply stores freshly read register values and updates dst with decoded engineering units.
func (rs *RegisterState) Apply(addrs []uint16, vals []uint16, dst *Telemetry) {
	n := len(addrs)
	if len(vals) < n {
		n = len(vals)
	}
	for i := 0; i < n; i++ {
		rs.raw[addrs[i]] = vals[i]
	}

	if v, ok := rs.raw[RegControllerTempC]; ok {
		dst.ControllerTempC = round1(float64(int16(v)) / 16.0)
	}
	if v, ok := rs.raw[RegBatteryVolts]; ok {
		dst.BatteryVolts = round2(float64(v) / 128.0)
	}
	if v, ok := rs.raw[RegBatteryAmps]; ok {
		dst.BatteryAmps = round1(float64(int16(v)) / 16.0)
	}
	if v, ok := rs.raw[RegMotorAmps]; ok {
		dst.MotorAmps = round1(float64(int16(v)) / 16.0)
	}
	if v, ok := rs.raw[RegMotorTempC]; ok {
		dst.MotorTempC = round1(float64(int16(v)))
	}
	if v, ok := rs.raw[RegRotorRPM]; ok {
		rpm := int(int16(v))
		if rpm < 0 {
			rpm = -rpm
		}
		dst.RPM = rpm
	}
	if v, ok := rs.raw[RegSOC]; ok {
		// Soc_puq24 is per-unit Q8 (0..256 -> 0..100%), verified live: 0x0068 (104) -> 41%.
		soc := int(math.Round((float64(v) / 256.0) * 100.0))
		if soc < 0 {
			soc = 0
		} else if soc > 100 {
			soc = 100
		}
		dst.SOCPercent = soc
	}
	if v, ok := rs.raw[RegSpeedMphX10]; ok {
		dst.SpeedMph = round1(float64(v) / 10.0)
	}
	if v, ok := rs.raw[RegSoftwareRevision]; ok && v > 0 {
		dst.FirmwareRev = fmt.Sprintf("%.3f", float64(v)/1000.0)
	}
	if v, ok := rs.raw[RegVehicleLocked]; ok {
		dst.Locked = v != 0
	}

	// Power in kW = (Volts * BatteryAmps) / 1000.
	kw := (dst.BatteryVolts * dst.BatteryAmps) / 1000.0
	if math.Abs(kw) < 0.05 {
		kw = 0
	}
	dst.PowerKW = round1(kw)

	// 32-bit odometer in hundredths of a mile.
	lo, hasLo := rs.raw[RegOdometerLow]
	hi, hasHi := rs.raw[RegOdometerHigh]
	if hasLo && hasHi {
		raw32 := (uint32(hi) << 16) | uint32(lo)
		dst.OdometerMiles = round1(float64(raw32) / 100.0)
	}

	if v, ok := rs.raw[RegTotalHoursX10]; ok {
		dst.RuntimeHours = round1(float64(v) / 10.0)
	}

	// Decode gear & status from SWITCHBITS + vehicle lock + faults.
	// Note: on EZ-GO TXT TAC2 harnesses, charger/brake switch bits can sit high at idle,
	// so only Locked / Forward / Reverse determine P/R/N/D.
	sw := rs.raw[RegSwitchBits]
	fwd := sw&SwitchBitForward != 0
	rev := sw&SwitchBitReverse != 0

	switch {
	case dst.Locked:
		dst.Gear = "P"
	case rev && !fwd:
		dst.Gear = "R"
	case fwd && !rev:
		dst.Gear = "D"
	default:
		dst.Gear = "N"
	}

	dst.Faults = decodeFaults(
		rs.raw[RegFaultGroup1],
		rs.raw[RegFaultGroup2],
		rs.raw[RegFaultGroup3],
		rs.raw[RegFaultGroup4],
	)

	switch {
	case len(dst.Faults) > 0:
		dst.StatusMessage = dst.Faults[0]
	case dst.Locked:
		dst.StatusMessage = "Cart locked"
	case dst.Gear == "N":
		dst.StatusMessage = "Select forward or reverse"
	case dst.Gear == "R":
		dst.StatusMessage = "Reverse"
	case dst.Gear == "D":
		dst.StatusMessage = "Ready to drive"
	default:
		dst.StatusMessage = "Parked"
	}
}

func decodeFaults(g1, g2, g3, g4 uint16) []string {
	var out []string
	appendBits := func(mask uint16, names map[uint16]string) {
		for bit := uint16(0); bit < 16; bit++ {
			if mask&(1<<bit) != 0 {
				if label, ok := names[bit]; ok {
					out = append(out, label)
				}
			}
		}
	}
	appendBits(g1, faultGroup1Names)
	appendBits(g2, faultGroup2Names)
	appendBits(g3, faultGroup3Names)
	appendBits(g4, faultGroup4Names)
	return out
}

var faultGroup1Names = map[uint16]string{
	0: "Throttle Fault",
	1: "Analog Brake Fault",
	2: "Charger Fault",
	3: "Controller Over-Temp",
	4: "Motor Over-Temp",
	5: "Solenoid High Resistance",
	6: "Parameter Table Invalid",
	7: "Brake Check Fault",
	8: "Brake Hold Fault",
	9: "Regen Resistor Fault",
}

var faultGroup2Names = map[uint16]string{
	0:  "Direction Switch Fault",
	1:  "Solenoid Not Closed",
	2:  "Pre-Charge Fault",
	3:  "Solenoid Fault",
	4:  "Brake Solenoid Fault",
	5:  "Brake Light Relay Fault",
	6:  "Reverse Buzzer Fault",
	7:  "Pre-Charge Too Fast",
	9:  "Low Bus Cap Voltage",
	10: "Start Not in Neutral",
}

var faultGroup3Names = map[uint16]string{
	0: "Bus Under-Voltage",
	1: "Bus Over-Voltage",
	2: "Motor Over-Current",
	3: "Brake Release Disconnected",
	4: "Throttle Dual-Output Mismatch",
}

var faultGroup4Names = map[uint16]string{
	0:  "Over-Current Fault",
	1:  "Over-Voltage Fault",
	2:  "Under-Voltage Fault",
	3:  "Over-Temperature Fault",
	4:  "Motor Current Fault",
	5:  "Power Stage Fault",
	6:  "Encoder A Fault",
	7:  "Encoder B Fault",
	8:  "Encoder C Fault",
	12: "Motor Over-Temp Fault",
	13: "Motor Overspeed Fault",
	14: "Torque Monitor Fault",
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
