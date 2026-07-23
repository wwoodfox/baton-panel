package wifi

import "testing"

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
