package system

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const systemctlPath = "/usr/bin/systemctl"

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
