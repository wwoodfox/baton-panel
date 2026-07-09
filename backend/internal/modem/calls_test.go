package modem

import (
	"testing"
	"time"
)

func TestParseVoiceCallList(t *testing.T) {
	out := `
modem.voice.call.length   : 2
modem.voice.call.value[1] : /org/freedesktop/ModemManager1/Call/0
modem.voice.call.value[2] : /org/freedesktop/ModemManager1/Call/1
`
	paths := parseVoiceCallList(out)
	if len(paths) != 2 {
		t.Fatalf("len(paths) = %d, want 2", len(paths))
	}
	if paths[0] != "/org/freedesktop/ModemManager1/Call/0" || paths[1] != "/org/freedesktop/ModemManager1/Call/1" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestParseCallFromKV(t *testing.T) {
	kv := map[string]string{
		"call.dbus-path":               "/org/freedesktop/ModemManager1/Call/7",
		"call.properties.number":       "+8613800000000",
		"call.properties.direction":    "incoming",
		"call.properties.state":        "ringing-in",
		"call.properties.state-reason": "incoming-new",
	}
	call := parseCallFromKV("/org/freedesktop/ModemManager1/Call/7", kv)
	if call.Index != 7 || call.Number != "+8613800000000" {
		t.Fatalf("call identity = %+v", call)
	}
	if call.Direction != "incoming" || call.State != "ringing-in" || call.StateReason != "incoming-new" {
		t.Fatalf("call state = %+v", call)
	}
	if !call.Active || call.Missed {
		t.Fatalf("call flags = active %v missed %v, want active incoming ring", call.Active, call.Missed)
	}
}

func TestApplyCallSnapshotMarksDisappearedRingingIncomingAsMissed(t *testing.T) {
	start := time.Date(2026, 7, 9, 16, 0, 0, 0, time.UTC)
	now := start.Add(30 * time.Second)
	history := []Call{
		{
			Index:     7,
			Path:      "/org/freedesktop/ModemManager1/Call/7",
			Number:    "+8613800000000",
			Direction: "incoming",
			State:     "ringing-in",
			StartedAt: start.Format(time.RFC3339),
			UpdatedAt: start.Format(time.RFC3339),
			Active:    true,
		},
	}

	next := applyCallSnapshot(history, nil, now, 50)
	if len(next) != 1 {
		t.Fatalf("len(next) = %d, want 1", len(next))
	}
	call := next[0]
	if call.Active {
		t.Fatalf("call still active: %+v", call)
	}
	if !call.Missed {
		t.Fatalf("call not marked missed: %+v", call)
	}
	if call.State != "terminated" || call.EndedAt != now.Format(time.RFC3339) {
		t.Fatalf("call termination = %+v", call)
	}
}

func TestCallMonitorGetAllReturnsEmptySlice(t *testing.T) {
	monitor := &CallMonitor{}
	if got := monitor.GetAll(); got == nil {
		t.Fatal("GetAll returned nil, want empty slice")
	}
}

func TestApplyCallSnapshotKeepsAnsweredIncomingNotMissed(t *testing.T) {
	start := time.Date(2026, 7, 9, 16, 0, 0, 0, time.UTC)
	now := start.Add(30 * time.Second)
	history := []Call{
		{
			Index:     7,
			Path:      "/org/freedesktop/ModemManager1/Call/7",
			Number:    "+8613800000000",
			Direction: "incoming",
			State:     "active",
			StartedAt: start.Format(time.RFC3339),
			UpdatedAt: start.Format(time.RFC3339),
			Active:    true,
		},
	}

	next := applyCallSnapshot(history, nil, now, 50)
	if next[0].Missed {
		t.Fatalf("answered call marked missed: %+v", next[0])
	}
}
