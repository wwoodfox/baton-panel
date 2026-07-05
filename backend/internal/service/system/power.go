package system

import (
	"os/exec"
)

// Power 重启或关机，通过 systemctl 调用。
func Power(action string) error {
	switch action {
	case "reboot", "shutdown":
		// systemctl poweroff/reboot
		cmd := exec.Command("systemctl", action)
		return cmd.Start()
	default:
		return nil
	}
}
