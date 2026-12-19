package system

import (
	"os"
	"strconv"
	"strings"
)

const (
	DefaultThermalZonePath = "/sys/class/thermal/thermal_zone0/temp"
	WarnTempC              = 75.0
	CriticalTempC          = 82.0
)

// ThermalStatus summarizes host SoC temperature (primarily Raspberry Pi 5 in high Austin heat).
type ThermalStatus struct {
	Available bool    `json:"available"`
	TempC     float64 `json:"tempC,omitempty"`
	Level     string  `json:"level,omitempty"` // "ok", "warn", "critical"
}

// ReadThermal reads Linux thermal_zone0 temperature in millidegrees Celsius.
// On non-Linux hosts (e.g., macOS), returns Available=false cleanly.
func ReadThermal(path string) ThermalStatus {
	if path == "" {
		path = DefaultThermalZonePath
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ThermalStatus{Available: false}
	}
	milliC, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil {
		return ThermalStatus{Available: false}
	}

	tempC := milliC / 1000.0
	level := "ok"
	switch {
	case tempC >= CriticalTempC:
		level = "critical"
	case tempC >= WarnTempC:
		level = "warn"
	}

	return ThermalStatus{
		Available: true,
		TempC:     tempC,
		Level:     level,
	}
}
