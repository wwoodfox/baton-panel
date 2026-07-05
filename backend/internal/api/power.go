package api

import "os/exec"

// powerAction 执行系统重启或关机。
func powerAction(action string) error {
	switch action {
	case "reboot":
		return exec.Command("systemctl", "reboot").Start()
	case "shutdown":
		return exec.Command("systemctl", "poweroff").Start()
	}
	return nil
}
