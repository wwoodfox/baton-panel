package proxy

import (
	"context"
	"os/exec"
	"testing"
)

func TestCommandServiceMapsLifecycleActions(t *testing.T) {
	var actions []string
	service := newCommandService("/opt/baton-panel/bin/mihomo-control", func(_ context.Context, command string, args ...string) ([]byte, error) {
		if command != "/opt/baton-panel/bin/mihomo-control" {
			t.Fatalf("command = %q", command)
		}
		actions = append(actions, args[0])
		return nil, nil
	})

	active, err := service.Active(context.Background(), "mihomo")
	if err != nil || !active {
		t.Fatalf("Active = %v, %v", active, err)
	}
	if err := service.SetEnabled(context.Background(), "mihomo", false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	if err := service.SetEnabled(context.Background(), "mihomo", true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	if err := service.Restart(context.Background(), "mihomo"); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	want := []string{"status", "stop", "start", "restart"}
	if len(actions) != len(want) {
		t.Fatalf("actions = %v, want %v", actions, want)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("actions = %v, want %v", actions, want)
		}
	}
}

func TestCommandServiceTreatsExitCodeThreeAsStopped(t *testing.T) {
	service := newCommandService("control", func(context.Context, string, ...string) ([]byte, error) {
		return exec.Command("sh", "-c", "exit 3").CombinedOutput()
	})
	active, err := service.Active(context.Background(), "mihomo")
	if err != nil || active {
		t.Fatalf("Active = %v, %v", active, err)
	}
}
