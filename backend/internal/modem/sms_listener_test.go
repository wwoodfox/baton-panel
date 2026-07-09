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
