package api

import "testing"

func TestPowerCommandUsesDDWRTCommands(t *testing.T) {
	command, args, ok := powerCommand("ddwrt", "reboot")
	if !ok || command != "/sbin/reboot" || len(args) != 0 {
		t.Fatalf("reboot command = %q %v %v", command, args, ok)
	}
	command, args, ok = powerCommand("ddwrt", "shutdown")
	if !ok || command != "/sbin/halt" || len(args) != 0 {
		t.Fatalf("shutdown command = %q %v %v", command, args, ok)
	}
}

func TestPowerCommandKeepsSystemdForBaton(t *testing.T) {
	command, args, ok := powerCommand("baton", "reboot")
	if !ok || command != "systemctl" || len(args) != 1 || args[0] != "reboot" {
		t.Fatalf("command = %q %v %v", command, args, ok)
	}
}
