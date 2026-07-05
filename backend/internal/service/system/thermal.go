package system

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readThermalZones 读取 /sys/class/thermal/thermal_zone*/temp。
// 值为毫摄氏度，转换为摄氏度。失败返回 nil（不影响主流程）。
func readThermalZones() []TempStats {
	matches, err := filepath.Glob("/sys/class/thermal/thermal_zone*")
	if err != nil {
		return nil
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
	return out
}
