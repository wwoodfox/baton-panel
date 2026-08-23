package system

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadThermalSourcesPrefersSysfs(t *testing.T) {
	root := t.TempDir()
	zone := filepath.Join(root, "thermal_zone0")
	if err := os.Mkdir(zone, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zone, "temp"), []byte("42750\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zone, "type"), []byte("cpu-thermal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dmu := filepath.Join(root, "dmu-temperature")
	if err := os.WriteFile(dmu, []byte("714\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	temps := readThermalSources(root, dmu)
	if len(temps) != 1 || temps[0].SensorKey != "cpu-thermal" || temps[0].Temperature != 42.75 {
		t.Fatalf("temps = %+v, want sysfs temperature", temps)
	}
}

func TestReadThermalSourcesFallsBackToDMU(t *testing.T) {
	root := t.TempDir()
	dmu := filepath.Join(root, "dmu-temperature")
	if err := os.WriteFile(dmu, []byte("714\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	temps := readThermalSources(root, dmu)
	if len(temps) != 1 || temps[0].SensorKey != "CPU" || temps[0].Temperature != 71.4 {
		t.Fatalf("temps = %+v, want DMU CPU temperature", temps)
	}
}

func TestParseDMUTemperatureAcceptsHumanReadableValue(t *testing.T) {
	temp, ok := parseDMUTemperature("CPU temperature : 64C")
	if !ok || temp != 64 {
		t.Fatalf("parseDMUTemperature() = (%v, %v), want (64, true)", temp, ok)
	}
}
