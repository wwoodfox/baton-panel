package modem

import (
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Service 通过 mmcli 管理 ModemManager 中的 4G 模组。
// modem 索引由 mmcli -L 输出自动探测，不需要手动配置。
// SMSListener 通过 D-Bus 实时监听短信（推荐），AT 客户端为旧方案兜底。
type Service struct {
	at          *ATClient
	listener    *SMSListener
	callMonitor *CallMonitor
}

func New() *Service {
	return &Service{at: NewATClient("")}
}

// SetATPort 设置 AT 串口路径。
func (s *Service) SetATPort(port string) {
	s.at = NewATClient(port)
}

// SetListener 注入短信监听器。
func (s *Service) SetListener(l *SMSListener) {
	s.listener = l
}

// DetectATPort 从 mmcli -m <idx> -K 输出中找 AT 端口。
// mmcli 输出 ports 形如 "wwan0at0 (at)"，我们取第一个标记为 (at) 的端口。
func (s *Service) DetectATPort() string {
	idx, err := s.resolvedIndex()
	if err != nil {
		return ""
	}
	out, err := run("mmcli", "-m", strconv.Itoa(idx), "-K")
	if err != nil {
		return ""
	}
	kv := parseKV(out)
	port := detectATPortFromKV(kv, func(port string) error {
		return NewATClient(port).ProbeSMS()
	})
	if port != "" {
		s.SetATPort(port)
	}
	return port
}

func detectATPortFromKV(kv map[string]string, probe func(string) error) string {
	ports := atPortsFromKV(kv)
	for i := len(ports) - 1; i >= 0; i-- {
		port := ports[i]
		if probe == nil || probe(port) == nil {
			return port
		}
	}
	if len(ports) > 0 {
		return ports[0]
	}
	return ""
}

func atPortsFromKV(kv map[string]string) []string {
	re := regexp.MustCompile(`^(\S+)\s*\(at\)`)
	var ports []string
	for i := 1; i <= 32; i++ {
		v := kv["modem.generic.ports.value["+strconv.Itoa(i)+"]"]
		if v == "" {
			break
		}
		if m := re.FindStringSubmatch(v); len(m) >= 2 {
			ports = append(ports, "/dev/"+m[1])
		}
	}
	return ports
}

// ModemPath 返回当前 modem 的 D-Bus path（如 /org/freedesktop/ModemManager1/Modem/0）。
// 用于 SMSListener 注册信号匹配。
func (s *Service) ModemPath() (string, error) {
	idx, err := s.resolvedIndex()
	if err != nil {
		return "", err
	}
	out, err := run("mmcli", "-m", strconv.Itoa(idx), "-K")
	if err != nil {
		return "", err
	}
	kv := parseKV(out)
	p := nonEmpty(kv["modem.dbus-path"])
	if p == "" {
		return "", errors.New("无法获取 modem dbus path")
	}
	return p, nil
}

// Modem 描述 4G 模组的状态。
type Modem struct {
	Index         int      `json:"index"`
	Path          string   `json:"path"`
	DeviceID      string   `json:"deviceId"`
	Manufacturer  string   `json:"manufacturer"`
	Model         string   `json:"model"`
	Revision      string   `json:"revision"`
	HWRevision    string   `json:"hwRevision"`
	IMEI          string   `json:"imei"`
	EquipmentID   string   `json:"equipmentId"`
	State         string   `json:"state"`
	PowerState    string   `json:"powerState"`
	Lock          string   `json:"lock"`
	Signal        Signal   `json:"signal"`
	OperatorID    string   `json:"operatorId"`
	Operator      string   `json:"operator"`
	Registration  string   `json:"registration"`
	PacketService string   `json:"packetService"`
	AccessTech    string   `json:"accessTech"`
	Band          string   `json:"band"`
	APN           string   `json:"apn"`
	IPType        string   `json:"ipType"`
	IP            string   `json:"ip"`
	Gateway       string   `json:"gateway"`
	DNS           []string `json:"dns"`
	IPv6          string   `json:"ipv6"`
	Uptime        int64    `json:"uptime"`
	RxBytes       int64    `json:"rxBytes"`
	TxBytes       int64    `json:"txBytes"`
	PrimaryPort   string   `json:"primaryPort"`
	SIMPath       string   `json:"simPath"`
	BearerPath    string   `json:"bearerPath"`
}

// Signal 描述信号质量。
type Signal struct {
	Quality int     `json:"quality"` // 0-100
	CSQ     int     `json:"csq"`     // 0-31
	RSRP    float64 `json:"rsrp"`    // dBm
	RSRQ    float64 `json:"rsrq"`    // dB
	SINR    float64 `json:"sinr"`    // dB
	SNR     float64 `json:"snr"`     // dB
}

// Status 返回 modem 的状态。
func (s *Service) Status() (*Modem, error) {
	idx, err := s.resolvedIndex()
	if err != nil {
		return nil, err
	}
	return s.getModem(idx)
}

// resolvedIndex 从 mmcli -L 输出中取第一个 modem 的真实索引（dbus path 末尾数字）。
func (s *Service) resolvedIndex() (int, error) {
	out, err := run("mmcli", "-L", "-K")
	if err != nil {
		return 0, err
	}
	re := regexp.MustCompile(`/ModemManager1/Modem/(\d+)`)
	m := re.FindStringSubmatch(out)
	if len(m) >= 2 {
		return strconv.Atoi(m[1])
	}
	re2 := regexp.MustCompile(`modem-list\[(\d+)\]`)
	m2 := re2.FindStringSubmatch(out)
	if len(m2) >= 2 {
		return strconv.Atoi(m2[1])
	}
	return 0, errors.New("未发现 modem（mmcli -L 无输出）")
}

// getModem 用 mmcli -m <idx> -K 获取详情，按真实字段名解析。
func (s *Service) getModem(idx int) (*Modem, error) {
	out, err := run("mmcli", "-m", strconv.Itoa(idx), "-K")
	if err != nil {
		return nil, err
	}
	kv := parseKV(out)
	m := &Modem{Index: idx}

	m.Path = kv["modem.dbus-path"]
	m.DeviceID = nonEmpty(kv["modem.generic.device-identifier"])
	m.Manufacturer = nonEmpty(kv["modem.generic.manufacturer"])
	m.Model = nonEmpty(kv["modem.generic.model"])
	m.Revision = nonEmpty(kv["modem.generic.revision"])
	m.HWRevision = nonEmpty(kv["modem.generic.hardware-revision"])
	m.EquipmentID = nonEmpty(kv["modem.generic.equipment-identifier"])
	m.PrimaryPort = nonEmpty(kv["modem.generic.primary-port"])
	m.SIMPath = nonEmpty(kv["modem.generic.sim"])

	m.Lock = nonEmpty(kv["modem.generic.unlock-required"])
	m.State = nonEmpty(kv["modem.generic.state"])
	m.PowerState = nonEmpty(kv["modem.generic.power-state"])
	m.AccessTech = nonEmpty(kv["modem.generic.access-technologies.value[1]"])
	if q := kv["modem.generic.signal-quality.value"]; q != "" {
		m.Signal.Quality = parseInt(q)
		m.Signal.CSQ = csqFromQuality(m.Signal.Quality)
	}

	m.IMEI = nonEmpty(kv["modem.3gpp.imei"])
	m.OperatorID = nonEmpty(kv["modem.3gpp.operator-code"])
	m.Operator = nonEmpty(kv["modem.3gpp.operator-name"])
	m.Registration = nonEmpty(kv["modem.3gpp.registration-state"])
	m.PacketService = nonEmpty(kv["modem.3gpp.packet-service-state"])

	// APN / IP type 来自 3GPP EPS initial-bearer
	m.APN = nonEmpty(kv["modem.3gpp.eps.initial-bearer.settings.apn"])
	m.IPType = nonEmpty(kv["modem.3gpp.eps.initial-bearer.settings.ip-type"])

	// 当前频段（取第一个 current-bands.value[1]）
	m.Band = nonEmpty(kv["modem.generic.current-bands.value[1]"])

	// bearer 路径：实际数据 bearer（modem.generic.bearers.value[1]）
	m.BearerPath = nonEmpty(kv["modem.generic.bearers.value[1]"])

	// 信号详情
	if sig, err := run("mmcli", "-m", strconv.Itoa(idx), "--signal-get", "-K"); err == nil {
		sigKV := parseKV(sig)
		m.Signal.RSRP = parseFloatDBM(sigKV["lte.rsrp"])
		m.Signal.RSRQ = parseFloatDBM(sigKV["lte.rsrq"])
		m.Signal.SNR = parseFloatDBM(sigKV["lte.snr"])
		if rssi := parseFloatDBM(sigKV["lte.rssi"]); rssi != 0 {
			m.Signal.CSQ = csqFromRSSI(rssi)
		}
	}

	// bearer 详情：IP、网关、DNS、连接时长、流量
	if m.BearerPath != "" {
		bi := s.bearerInfo(m.BearerPath)
		if bi.APN != "" {
			m.APN = bi.APN
		}
		m.IP = bi.IP
		m.Gateway = bi.Gateway
		m.DNS = bi.DNS
		m.IPv6 = bi.IPv6
		m.Uptime = bi.Uptime
		m.RxBytes = bi.RxBytes
		m.TxBytes = bi.TxBytes
	}

	return m, nil
}

// BearerInfo 从 bearer 详情获取的全部信息。
type BearerInfo struct {
	APN     string
	IP      string
	Gateway string
	DNS     []string
	IPv6    string
	Uptime  int64
	RxBytes int64
	TxBytes int64
}

// bearerInfo 从 bearer 获取 APN、IP、网关、DNS、连接时长、流量。
func (s *Service) bearerInfo(path string) BearerInfo {
	re := regexp.MustCompile(`/Bearer/(\d+)$`)
	mm := re.FindStringSubmatch(path)
	if len(mm) < 2 {
		return BearerInfo{}
	}
	out, err := run("mmcli", "-b", mm[1], "-K")
	if err != nil {
		return BearerInfo{}
	}
	kv := parseKV(out)
	bi := BearerInfo{
		APN:     nonEmpty(kv["bearer.properties.apn"]),
		IP:      nonEmpty(kv["bearer.ipv4-config.address"]),
		Gateway: nonEmpty(kv["bearer.ipv4-config.gateway"]),
		IPv6:    nonEmpty(kv["bearer.ipv6-config.address"]),
		Uptime:  parseInt64(kv["bearer.stats.duration"]),
		RxBytes: parseInt64(kv["bearer.stats.bytes-rx"]),
		TxBytes: parseInt64(kv["bearer.stats.bytes-tx"]),
	}
	// DNS：可能有多个
	if kv["bearer.ipv4-config.dns.value[1]"] != "" {
		for i := 1; ; i++ {
			key := "bearer.ipv4-config.dns.value[" + strconv.Itoa(i) + "]"
			v := nonEmpty(kv[key])
			if v == "" {
				break
			}
			bi.DNS = append(bi.DNS, v)
		}
	}
	return bi
}

// Connect 发起数据连接。
func (s *Service) Connect(apn string) error {
	idx, err := s.resolvedIndex()
	if err != nil {
		return err
	}
	args := []string{"-m", strconv.Itoa(idx), "simple-connect"}
	if apn != "" {
		args = append(args, "apn="+apn)
	}
	_, err = run("mmcli", args...)
	return err
}

// Disconnect 断开数据连接。
func (s *Service) Disconnect() error {
	idx, err := s.resolvedIndex()
	if err != nil {
		return err
	}
	_, err = run("mmcli", "-m", strconv.Itoa(idx), "simple-disconnect")
	return err
}

// Enable 启用 modem。
func (s *Service) Enable() error {
	idx, err := s.resolvedIndex()
	if err != nil {
		return err
	}
	_, err = run("mmcli", "-m", strconv.Itoa(idx), "--enable")
	return err
}

// Disable 禁用 modem。
func (s *Service) Disable() error {
	idx, err := s.resolvedIndex()
	if err != nil {
		return err
	}
	_, err = run("mmcli", "-m", strconv.Itoa(idx), "--disable")
	return err
}

// run 执行命令并返回 stdout。
func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", errors.New(name + ": " + string(ee.Stderr))
		}
		return "", err
	}
	return string(out), nil
}

// parseKV 解析 mmcli -K 的 "key : value" 输出。
func parseKV(out string) map[string]string {
	m := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		m[k] = v
	}
	return m
}

// nonEmpty 把 "--"（mmcli 的空值标记）转为空字符串。
func nonEmpty(s string) string {
	s = strings.TrimSpace(s)
	if s == "--" || s == "" {
		return ""
	}
	return s
}

// parsePercent 从 "100% (recent)" 解析出 100。
func parsePercent(s string) int {
	re := regexp.MustCompile(`(\d+)`)
	m := re.FindStringSubmatch(s)
	if len(m) >= 2 {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// parseFloatDBM 从 "-85 dBm" 解析出 -85。
func parseFloatDBM(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "--" {
		return 0
	}
	re := regexp.MustCompile(`-?\d+(\.\d+)?`)
	m := re.FindStringSubmatch(s)
	if len(m) >= 1 {
		f, _ := strconv.ParseFloat(m[0], 64)
		return f
	}
	return 0
}

// csqFromQuality 从 0-100 的 quality 估算 CSQ（0-31）。
func csqFromQuality(q int) int {
	if q <= 0 {
		return 0
	}
	return int(float64(q) / 100 * 31)
}

// csqFromRSSI 从 RSSI(dBm) 估算 CSQ：CSQ = (RSSI + 113) / 2。
func csqFromRSSI(rssi float64) int {
	csq := int((rssi + 113) / 2)
	if csq < 0 {
		csq = 0
	}
	if csq > 31 {
		csq = 31
	}
	return csq
}

func parseInt(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}
