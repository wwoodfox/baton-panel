package api

import (
	"os/exec"
	"strings"
)

// powerAction 执行系统重启或关机。
func powerAction(platform, action string) error {
	command, args, ok := powerCommand(platform, action)
	if !ok {
		return nil
	}
	return exec.Command(command, args...).Start()
}

func powerCommand(platform, action string) (string, []string, bool) {
	if strings.EqualFold(strings.TrimSpace(platform), "ddwrt") {
		switch action {
		case "reboot":
			return "/sbin/reboot", nil, true
		case "shutdown":
			return "/sbin/halt", nil, true
		}
		return "", nil, false
	}
	switch action {
	case "reboot":
		return "systemctl", []string{"reboot"}, true
	case "shutdown":
		return "systemctl", []string{"poweroff"}, true
	}
	return "", nil, false
}
