package modem

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestSMSFromDBusPropertiesUsesDirectModemManagerFields(t *testing.T) {
	sms, ok := smsFromDBusProperties("/org/freedesktop/ModemManager1/SMS/0", map[string]dbus.Variant{
		"State":     dbus.MakeVariant(uint32(3)),
		"Number":    dbus.MakeVariant("10086"),
		"Text":      dbus.MakeVariant("移动短信内容"),
		"Timestamp": dbus.MakeVariant("2026-07-08T16:41:56+08"),
		"SMSC":      dbus.MakeVariant("+8613800200585"),
		"Storage":   dbus.MakeVariant(uint32(2)),
	})
	if !ok {
		t.Fatal("smsFromDBusProperties returned ok=false, want received SMS")
	}
	if sms.Index != 0 || sms.Path != "/org/freedesktop/ModemManager1/SMS/0" {
		t.Fatalf("identity = index %d path %q", sms.Index, sms.Path)
	}
	if sms.Number != "10086" {
		t.Fatalf("Number = %q, want 10086", sms.Number)
	}
	if sms.Text != "移动短信内容" {
		t.Fatalf("Text = %q, want content", sms.Text)
	}
	if sms.Timestamp != "2026-07-08T16:41:56+08:00" {
		t.Fatalf("Timestamp = %q, want normalized ModemManager timestamp", sms.Timestamp)
	}
	if sms.SMSC != "+8613800200585" {
		t.Fatalf("SMSC = %q, want +8613800200585", sms.SMSC)
	}
	if sms.Storage != "me" {
		t.Fatalf("Storage = %q, want me", sms.Storage)
	}
}

func TestNormalizeSMSTimestampAddsTimezoneMinutes(t *testing.T) {
	got := normalizeSMSTimestamp("2026-07-08T16:41:56+08")
	if got != "2026-07-08T16:41:56+08:00" {
		t.Fatalf("normalizeSMSTimestamp = %q, want +08:00 timezone", got)
	}
}

func TestMergeSMSKeepsFreshFieldsOverBlankCache(t *testing.T) {
	merged := mergeSMSFields(
		SMS{Index: 0, Path: "/org/freedesktop/ModemManager1/SMS/0"},
		SMS{Index: 0, Path: "/org/freedesktop/ModemManager1/SMS/0", Number: "10086", Text: "已恢复", Timestamp: "2026-07-08T16:41:56+08", SMSC: "+8613800200585", Storage: "me"},
	)
	if merged.Number != "10086" || merged.Text != "已恢复" || merged.Timestamp == "" {
		t.Fatalf("merged = %+v, want fresh non-empty fields", merged)
	}
}

func TestSMSListenerKeepsHistoryWhenModemIndexIsReused(t *testing.T) {
	listener := &SMSListener{cache: make(map[string]SMS)}

	first := SMS{
		Index:     0,
		Path:      "/org/freedesktop/ModemManager1/SMS/0",
		Number:    "10086",
		Text:      "first",
		Timestamp: "2026-07-10T10:00:00+08:00",
		State:     "received",
	}
	second := SMS{
		Index:     0,
		Path:      "/org/freedesktop/ModemManager1/SMS/0",
		Number:    "10086",
		Text:      "second",
		Timestamp: "2026-07-11T10:00:00+08:00",
		State:     "received",
	}

	listener.upsert(first)
	listener.upsert(second)

	got := listener.GetAll()
	if len(got) != 2 {
		t.Fatalf("len(GetAll()) = %d, want 2: %+v", len(got), got)
	}
	if got[0].Text != "second" || got[1].Text != "first" {
		t.Fatalf("history order/text = %+v, want second then first", got)
	}
	if got[0].ID == "" || got[1].ID == "" || got[0].ID == got[1].ID {
		t.Fatalf("ids = %q %q, want stable distinct IDs", got[0].ID, got[1].ID)
	}
}

func TestSMSListenerMergesSameMessageByFingerprint(t *testing.T) {
	listener := &SMSListener{cache: make(map[string]SMS)}
	first := SMS{
		Index:     0,
		Path:      "/org/freedesktop/ModemManager1/SMS/0",
		Number:    "10086",
		Text:      "same",
		Timestamp: "2026-07-10T10:00:00+08:00",
		State:     "received",
	}
	second := first
	second.Path = "/org/freedesktop/ModemManager1/SMS/1"
	second.Index = 1
	second.SMSC = "+8613800200585"

	listener.upsert(first)
	listener.upsert(second)

	got := listener.GetAll()
	if len(got) != 1 {
		t.Fatalf("len(GetAll()) = %d, want 1: %+v", len(got), got)
	}
	if got[0].Index != 1 || got[0].SMSC != "+8613800200585" {
		t.Fatalf("merged SMS = %+v, want latest modem identity with enriched fields", got[0])
	}
}
