package system

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const (
	systemctlPath            = "/usr/bin/systemctl"
	HotspotUpdateServiceName = "knattleikr-hotspot-update.service"
	DefaultHotspotStatusPath = "/var/lib/knattleikr/hotspot-update-status.json"
)

// HotspotUpdateStatus describes the last or in-progress on-demand hotspot OTA update.
type HotspotUpdateStatus struct {
	State     string `json:"state"` // "idle", "running", "ok", "error"
	Message   string `json:"message,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// CanPowerOff reports whether this host platform supports clean systemd poweroff.
func CanPowerOff() bool {
	return runtime.GOOS == "linux"
}

// CheckPowerOffPermission verifies synchronously that the process can invoke `systemctl poweroff`
// without an interactive password prompt, so API callers fail loud if sudoers is missing.
func CheckPowerOffPermission() error {
	if !CanPowerOff() {
		return errors.New("system poweroff is only supported on Linux")
	}
	if os.Geteuid() == 0 {
		return nil
	}
	out, err := exec.Command("sudo", "-n", "-l", systemctlPath, "poweroff").CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("poweroff not permitted (%s)", msg)
	}
	return nil
}

// PowerOff initiates a clean Linux host shutdown via systemd.
func PowerOff() error {
	if !CanPowerOff() {
		return errors.New("system poweroff is only supported on Linux")
	}
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.Command(systemctlPath, "poweroff")
	} else {
		cmd = exec.Command("sudo", "-n", systemctlPath, "poweroff")
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("systemctl poweroff failed: %s", msg)
	}
	return nil
}

// CheckHotspotUpdatePermission verifies synchronously that the process can start
// knattleikr-hotspot-update.service without an interactive password prompt.
func CheckHotspotUpdatePermission() error {
	if !CanPowerOff() {
		return errors.New("hotspot update is only supported on Linux")
	}
	if os.Geteuid() == 0 {
		return nil
	}
	out, err := exec.Command("sudo", "-n", "-l", systemctlPath, "start", "--no-block", HotspotUpdateServiceName).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("hotspot update not permitted (%s)", msg)
	}
	return nil
}

// StartHotspotUpdate triggers knattleikr-hotspot-update.service asynchronously in its own cgroup.
func StartHotspotUpdate() error {
	if !CanPowerOff() {
		return errors.New("hotspot update is only supported on Linux")
	}
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.Command(systemctlPath, "start", "--no-block", HotspotUpdateServiceName)
	} else {
		cmd = exec.Command("sudo", "-n", systemctlPath, "start", "--no-block", HotspotUpdateServiceName)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("failed to start hotspot update: %s", msg)
	}
	return nil
}

// ReadHotspotUpdateStatus reads the status JSON written by knattleikr-hotspot-update.
func ReadHotspotUpdateStatus(path string) HotspotUpdateStatus {
	if path == "" {
		path = DefaultHotspotStatusPath
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return HotspotUpdateStatus{State: "idle"}
	}
	var st HotspotUpdateStatus
	if err := json.Unmarshal(raw, &st); err != nil || st.State == "" {
		return HotspotUpdateStatus{State: "idle"}
	}
	return st
}
