package location

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCertificatePEMIsReusableRootCertificate(t *testing.T) {
	dir := t.TempDir()
	svc, err := New(Config{
		StateFile:       filepath.Join(dir, "state.json"),
		CertificateFile: filepath.Join(dir, "ca.pem"),
		KeyFile:         filepath.Join(dir, "ca-key.pem"),
		DNSConfigDir:    filepath.Join(dir, "dnsmasq.d"),
		WiFiInterface:   "lo",
	})
	if err != nil {
		t.Fatal(err)
	}
	certificatePEM, err := svc.CertificatePEM()
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certificatePEM)
	if block == nil {
		t.Fatal("certificate is not PEM")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !certificate.IsCA || certificate.Subject.CommonName != "Baton Panel Apple Location CA" {
		t.Fatalf("unexpected certificate: %+v", certificate.Subject)
	}
	if status := svc.Status(); !status.CertificateOK {
		t.Fatal("status does not report generated certificate")
	}
	profile, err := svc.CertificateProfile()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(profile, []byte("com.apple.security.root")) || !bytes.Contains(profile, []byte("Baton Apple Location CA")) {
		t.Fatalf("unexpected iOS profile: %s", profile)
	}
}

func TestRestoreStartsEnabledLocationProxy(t *testing.T) {
	dir := t.TempDir()
	config := Config{
		StateFile:       filepath.Join(dir, "state.json"),
		EventFile:       filepath.Join(dir, "events.json"),
		CertificateFile: filepath.Join(dir, "ca.pem"),
		KeyFile:         filepath.Join(dir, "ca-key.pem"),
		DNSConfigDir:    filepath.Join(dir, "dnsmasq.d"),
		WiFiInterface:   "lo",
		ListenAddr:      "127.0.0.1:0",
	}
	svc, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	svc.settings = Settings{Enabled: true, Name: "英国伦敦", Latitude: 51.5074, Longitude: -0.1278, Accuracy: 25}
	if err := svc.saveLocked(); err != nil {
		t.Fatal(err)
	}

	restarted, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Restore(); err != nil {
		t.Fatal(err)
	}
	defer restarted.stopLocked(context.Background())
	if !restarted.Status().Listening {
		t.Fatal("enabled location proxy was not restored")
	}
}

func TestEventsPersistAndCanBeCleared(t *testing.T) {
	dir := t.TempDir()
	config := Config{
		StateFile:     filepath.Join(dir, "state.json"),
		EventFile:     filepath.Join(dir, "events.json"),
		WiFiInterface: "lo",
	}
	svc, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	svc.record(Event{
		At:               time.Date(2026, 8, 18, 7, 0, 0, 0, time.UTC),
		ClientIP:         "192.168.99.105",
		Host:             "gs-loc.apple.com",
		TargetName:       "英国伦敦",
		Latitude:         51.5074,
		Longitude:        -0.1278,
		LocationsPatched: 1,
		Result:           "patched",
	})

	restarted, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	events := restarted.Events()
	if len(events) != 1 || events[0].ClientIP != "192.168.99.105" || events[0].Result != "patched" {
		t.Fatalf("events = %+v, want persisted patched event", events)
	}
	if removed, err := restarted.ClearEvents(); err != nil || removed != 1 {
		t.Fatalf("ClearEvents = (%d, %v), want (1, nil)", removed, err)
	}
	if events := restarted.Events(); len(events) != 0 {
		t.Fatalf("events after clear = %+v", events)
	}
}

func TestCorruptEventHistoryDoesNotPreventStartup(t *testing.T) {
	dir := t.TempDir()
	eventFile := filepath.Join(dir, "events.json")
	if err := os.WriteFile(eventFile, []byte("\x00\x00"), 0o600); err != nil {
		t.Fatal(err)
	}

	svc, err := New(Config{StateFile: filepath.Join(dir, "state.json"), EventFile: eventFile, WiFiInterface: "lo"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if len(svc.Events()) != 0 {
		t.Fatalf("events = %#v, want none", svc.Events())
	}
	matches, err := filepath.Glob(eventFile + ".corrupt-*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("corrupt history backup = %v, err=%v", matches, err)
	}
}

func TestUpdateRejectsInvalidCoordinates(t *testing.T) {
	dir := t.TempDir()
	svc, err := New(Config{StateFile: filepath.Join(dir, "state.json"), WiFiInterface: "lo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(Settings{Latitude: 91, Longitude: 0, Accuracy: 25}); err == nil {
		t.Fatal("invalid latitude accepted")
	}
}

func TestDefaultConfigUsesNetworkManagerHotspotDNS(t *testing.T) {
	config := DefaultConfig("wlan0")
	if config.DNSConfigDir != "/etc/NetworkManager/dnsmasq-shared.d" || config.DNSPIDFile != "/run/nm-dnsmasq-wlan0.pid" {
		t.Fatalf("unexpected DNS configuration: %+v", config)
	}
}
