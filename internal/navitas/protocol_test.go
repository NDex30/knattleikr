package navitas

import (
	"bytes"
	"encoding/hex"
	"math"
	"testing"
)

func TestBuildReadPacketMatchesCapturedTAC2Frame(t *testing.T) {
	// Verified live against TAC_0850500045: read registers [1, 40].
	pkt, padded, err := BuildReadPacket([]uint16{1, 40})
	if err != nil {
		t.Fatalf("BuildReadPacket failed: %v", err)
	}
	if len(padded) != 2 || padded[0] != 1 || padded[1] != 40 {
		t.Fatalf("unexpected padded addrs: %v", padded)
	}
	want, _ := hex.DecodeString("02544143002002012826c103")
	if !bytes.Equal(pkt, want) {
		t.Fatalf("packet mismatch:\n got: %x\nwant: %x", pkt, want)
	}

	// Odd-length read in bank 1 (256..511) must duplicate the last address and use cmd 0x23.
	pktH, paddedH, err := BuildReadPacket([]uint16{RegTotalHoursX10})
	if err != nil {
		t.Fatalf("BuildReadPacket hours failed: %v", err)
	}
	if len(paddedH) != 2 || paddedH[0] != RegTotalHoursX10 || paddedH[1] != RegTotalHoursX10 {
		t.Fatalf("expected odd-count duplication, got %v", paddedH)
	}
	if pktH[5] != 0x23 || pktH[6] != 2 || pktH[7] != byte(RegTotalHoursX10-256) {
		t.Fatalf("unexpected bank 1 packet header: %x", pktH)
	}
}

func TestFrameAssemblerDecodesCapturedLiveReplyAndChunking(t *testing.T) {
	// Live reply captured from TAC_0850500045: VBATVDC = 0x19cd = 51.60V.
	raw, _ := hex.DecodeString("0254414300200419cd60286e5203")

	var asm FrameAssembler
	// Feed in two BLE chunks (including leading stale garbage bytes to verify STX resync).
	vals, done, err := asm.Push(append([]byte{0x99, 0xaa}, raw[:9]...))
	if err != nil || done || vals != nil {
		t.Fatalf("expected incomplete chunk 1, got vals=%v done=%v err=%v", vals, done, err)
	}
	vals, done, err = asm.Push(raw[9:])
	if err != nil || !done {
		t.Fatalf("expected complete frame on chunk 2, got done=%v err=%v", done, err)
	}
	if len(vals) != 2 || vals[0] != 0x19cd || vals[1] != 0x6028 {
		t.Fatalf("unexpected decoded register values: %#x", vals)
	}

	rs := NewRegisterState()
	var tel Telemetry
	rs.Apply([]uint16{RegBatteryVolts, 40}, vals, &tel)
	if math.Abs(tel.BatteryVolts-51.60) > 0.01 {
		t.Fatalf("expected 51.60V, got %.2fV", tel.BatteryVolts)
	}
}

func TestFrameAssemblerRejectsCorruptedChecksum(t *testing.T) {
	raw, _ := hex.DecodeString("0254414300200419cd60286e5203")
	raw[8] ^= 0xff // flip a voltage byte
	var asm FrameAssembler
	if _, _, err := asm.Push(raw); err == nil {
		t.Fatal("expected checksum error on corrupted frame")
	}
}

func TestRegisterStateEngineeringUnitsGearAndFaults(t *testing.T) {
	rs := NewRegisterState()
	var tel Telemetry

	// Simulate: 23.25°C controller, 51.60V, -16.0A regen, 6°C (~43°F) motor, 1200 RPM, 41% SOC (104/256), Forward switch, 14.5 MPH, 877.30 mi.
	rawNeg := int16(-16 * 16)
	neg16Amps := uint16(rawNeg)
	odomRaw := uint32(87730) // 877.30 miles
	rs.Apply(
		PollGroupFast,
		[]uint16{
			372,                 // 372 / 16 = 23.25°C
			0x19cd,              // 51.60V
			neg16Amps,           // -16.0A regen
			6,                   // 6°C (~43°F) motor
			1200,                // 1200 RPM
			0x0068,              // 104 / 256 * 100 = 40.6% -> 41% SOC
			SwitchBitForward,    // D
			145,                 // 14.5 MPH
			uint16(odomRaw),     // odom low
			uint16(odomRaw >> 16), // odom high
		},
		&tel,
	)
	rs.Apply(PollGroupHours, []uint16{659}, &tel) // 65.9H
	rs.Apply(
		[]uint16{RegSoftwareRevision, RegFaultGroup1, RegFaultGroup3},
		[]uint16{5210, 1 << 3, 1 << 0}, // Controller Over-Temp + Bus Under-Voltage
		&tel,
	)

	if tel.Gear != "D" {
		t.Fatalf("expected Gear D, got %q", tel.Gear)
	}
	if tel.SpeedMph != 14.5 || tel.RPM != 1200 || tel.SOCPercent != 41 {
		t.Fatalf("unexpected speed/rpm/soc: %+v", tel)
	}
	if tel.BatteryAmps != -16.0 || tel.PowerKW >= 0 {
		t.Fatalf("expected negative regen amps/kW, got %.1fA / %.1fkW", tel.BatteryAmps, tel.PowerKW)
	}
	if tel.OdometerMiles != 877.3 || tel.RuntimeHours != 65.9 {
		t.Fatalf("unexpected odom/hours: %.1f mi / %.1f H", tel.OdometerMiles, tel.RuntimeHours)
	}
	if tel.FirmwareRev != "5.210" {
		t.Fatalf("expected firmware 5.210, got %q", tel.FirmwareRev)
	}
	if len(tel.Faults) != 2 || tel.StatusMessage != "Controller Over-Temp" {
		t.Fatalf("unexpected faults=%v status=%q", tel.Faults, tel.StatusMessage)
	}
}

func TestLiveCapturedTAC0850500045Frames(t *testing.T) {
	// Actual multi-chunk BLE notifications captured from TAC_0850500045 (matching IMG_0716.jpg).
	p1Chunk1, _ := hex.DecodeString("02544143002014017419cd000000060000006801")
	p1Chunk2, _ := hex.DecodeString("91000056bc0001809103")
	p2Chunk1, _ := hex.DecodeString("0254414300200c271b0050000000000000000099")
	p2Chunk2, _ := hex.DecodeString("ce03")
	p3Frame, _ := hex.DecodeString("02544143002304029302932d0803")

	var asm FrameAssembler
	rs := NewRegisterState()
	var tel Telemetry

	if _, done, err := asm.Push(p1Chunk1); err != nil || done {
		t.Fatalf("p1 chunk 1: done=%v err=%v", done, err)
	}
	vals1, done, err := asm.Push(p1Chunk2)
	if err != nil || !done {
		t.Fatalf("p1 chunk 2: done=%v err=%v", done, err)
	}
	rs.Apply(PollGroupFast, vals1, &tel)

	if _, done, err := asm.Push(p2Chunk1); err != nil || done {
		t.Fatalf("p2 chunk 1: done=%v err=%v", done, err)
	}
	vals2, done, err := asm.Push(p2Chunk2)
	if err != nil || !done {
		t.Fatalf("p2 chunk 2: done=%v err=%v", done, err)
	}
	rs.Apply([]uint16{RegSoftwareRevision, RegMotorAmps, RegFaultGroup1, RegFaultGroup2, RegFaultGroup3, RegFaultGroup4}, vals2, &tel)

	vals3, done, err := asm.Push(p3Frame)
	if err != nil || !done {
		t.Fatalf("p3 frame: done=%v err=%v", done, err)
	}
	rs.Apply([]uint16{RegTotalHoursX10, RegTotalHoursX10}, vals3, &tel)

	if tel.SOCPercent != 41 {
		t.Fatalf("want SOC 41%%, got %d%%", tel.SOCPercent)
	}
	if tel.BatteryVolts != 51.6 {
		t.Fatalf("want 51.6V, got %.2fV", tel.BatteryVolts)
	}
	if tel.MotorTempC != 6 {
		t.Fatalf("want motor temp 6°C (43°F), got %.1f°C", tel.MotorTempC)
	}
	if tel.OdometerMiles != 877.4 {
		t.Fatalf("want 877.4 mi, got %.1f mi", tel.OdometerMiles)
	}
	if tel.RuntimeHours != 65.9 {
		t.Fatalf("want 65.9H, got %.1fH", tel.RuntimeHours)
	}
	if tel.Gear != "N" || tel.StatusMessage != "Select forward or reverse" {
		t.Fatalf("want Gear N / Select forward or reverse, got %q / %q", tel.Gear, tel.StatusMessage)
	}
	if tel.FirmwareRev != "10.011" {
		t.Fatalf("want firmware 10.011, got %q", tel.FirmwareRev)
	}
}
