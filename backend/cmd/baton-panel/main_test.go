package main

import (
	"testing"
	"time"
)

func TestDashboardPushInterval(t *testing.T) {
	if dashboardPushInterval != 5*time.Second {
		t.Fatalf("dashboardPushInterval = %s, want 5s", dashboardPushInterval)
	}
}
