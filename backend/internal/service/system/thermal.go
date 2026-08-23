package system

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var dmuTemperatureNumber = regexp.MustCompile(`[-+]?(?:\d+(?:\.\d*)?|\.\d+)`)

// readThermalZones reads standard Linux thermal zones first, then falls back to
// Broadcom/DD-WRT's /proc/dmu/temperature when thermal sysfs is unavailable.
func readThermalZones() []TempStats {
	return readThermalSources("/sys/class/thermal", "/proc/dmu/temperature")
}

func readThermalSources(thermalRoot, dmuTemperaturePath string) []TempStats {
	matches, err := filepath.Glob(filepath.Join(thermalRoot, "thermal_zone*"))
	if err != nil {
		return readDMUTemperature(dmuTemperaturePath)
	}
	var out []TempStats
	for _, z := range matches {
		tempB, err := os.ReadFile(filepath.Join(z, "temp"))
		if err != nil {
			continue
		}
		raw := strings.TrimSpace(string(tempB))
		// 多数是毫摄氏度整数，部分是浮点
		var milli float64
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			milli = v
		} else {
			continue
		}
		temp := milli / 1000.0

		// type 文件给出 sensor 名，如 xcool-thermal
		typ := z
		if t, err := os.ReadFile(filepath.Join(z, "type")); err == nil {
			typ = strings.TrimSpace(string(t))
		}
		out = append(out, TempStats{SensorKey: typ, Temperature: temp})
	}
	if len(out) > 0 {
		return out
	}
	return readDMUTemperature(dmuTemperaturePath)
}

func readDMUTemperature(path string) []TempStats {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	temp, ok := parseDMUTemperature(string(raw))
	if !ok {
		return nil
	}
	return []TempStats{{SensorKey: "CPU", Temperature: temp}}
}

func parseDMUTemperature(raw string) (float64, bool) {
	value := dmuTemperatureNumber.FindString(strings.TrimSpace(raw))
	if value == "" {
		return 0, false
	}
	temp, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, false
	}

	// DD-WRT exposes this source as tenths of a degree, e.g. 714 means 71.4 C.
	if temp >= 200 {
		temp /= 10
	}
	if temp < -40 || temp > 150 {
		return 0, false
	}
	return temp, true
}
