package wifi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeMAC(t *testing.T) {
	got, err := normalizeMAC(" AA:BB:CC:DD:EE:FF ")
	if err != nil {
		t.Fatalf("normalizeMAC returned error: %v", err)
	}
	if got != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("normalizeMAC = %q", got)
	}
}

func TestNormalizeMACRejectsInvalid(t *testing.T) {
	for _, mac := range []string{
		"",
		"aa:bb:cc:dd:ee",
		"aa:bb:cc:dd:ee:ff:00",
		"aa-bb-cc-dd-ee-ff",
		"not-a-mac",
	} {
		if _, err := normalizeMAC(mac); err == nil {
			t.Fatalf("normalizeMAC(%q) returned nil error", mac)
		}
	}
}

func TestHostapdStatusReadsDedicatedHotspotConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hostapd.conf")
	if err := os.WriteFile(path, []byte("interface=wlan0\nssid=PantherX2-199\nchannel=6\nwpa=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := &Service{iface: "wlan0", manager: managerHostapd, hostapdPath: path}
	status, err := service.Status()
	if err != nil {
		t.Fatalf("Status returned error: %v", err)
	}
	if status.SSID != "PantherX2-199" || status.Channel != 6 || status.Security != "WPA2" || status.Mode != "ap" || status.Manager != managerHostapd {
		t.Fatalf("status = %+v", status)
	}
}
