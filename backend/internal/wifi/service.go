package wifi

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Service 通过 nmcli 管理 NetworkManager 热点连接。
// 适用于本腾 U4 上用 NetworkManager + create_ap 风格创建的热点。
type Service struct {
	// iface 默认 wlan0，可在配置里覆盖
	iface       string
	manager     string
	hostapdPath string
}

const (
	managerNetworkManager = "networkmanager"
	managerHostapd        = "hostapd"
	hostapdService        = "baton-hotspot"
	hostapdConfig         = "/etc/baton-hotspot/hostapd.conf"
)

func New(iface string) *Service {
	if iface == "" {
		iface = "wlan0"
	}
	return &Service{iface: iface, manager: managerNetworkManager}
}

// NewHostapd manages the dedicated hotspot service used on Panther X2.
// NetworkManager must not manage the AP interface on this platform.
func NewHostapd(iface string) *Service {
	if iface == "" {
		iface = "wlan0"
	}
	return &Service{iface: iface, manager: managerHostapd, hostapdPath: hostapdConfig}
}

// Hotspot 描述当前热点状态。
type Hotspot struct {
	Active   bool   `json:"active"`
	SSID     string `json:"ssid"`
	Iface    string `json:"iface"`
	ConnName string `json:"connName"` // NetworkManager 连接名
	Security string `json:"security"` // WPA2 / open
	Channel  int    `json:"channel"`
	IP       string `json:"ip"`   // 热点网关 IP
	Mode     string `json:"mode"` // ap / infra
	Manager  string `json:"manager"`
}

// Status 返回当前热点状态。如果没有热点连接，返回 active=false。
func (s *Service) Status() (*Hotspot, error) {
	if s.manager == managerHostapd {
		return s.hostapdStatus()
	}
	// nmcli -t -f NAME,TYPE,DEVICE connection show --active
	out, err := run("nmcli", "-t", "-f", "NAME,TYPE,DEVICE,STATE", "connection", "show", "--active")
	if err != nil {
		return nil, err
	}
	h := &Hotspot{Iface: s.iface, Manager: managerNetworkManager}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(line, ":")
		if len(parts) < 4 {
			continue
		}
		name, typ, dev, state := parts[0], parts[1], parts[2], parts[3]
		// 802-11-wireless 类型且在 wlan 设备上 = 热点或客户端
		if typ != "802-11-wireless" {
			continue
		}
		if dev != s.iface {
			continue
		}
		h.ConnName = name
		h.Active = state == "activated" || state == "activating"
		// 读取连接详情
		s.fillConn(h, name)
		break
	}
	if h.IP == "" {
		h.IP = s.ifaceIP()
	}
	return h, nil
}

func (s *Service) hostapdStatus() (*Hotspot, error) {
	h := &Hotspot{
		Active:   serviceActive(hostapdService),
		Iface:    s.iface,
		ConnName: hostapdService,
		Mode:     "ap",
		Manager:  managerHostapd,
		IP:       s.ifaceIP(),
	}
	path := s.hostapdPath
	if path == "" {
		path = hostapdConfig
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "ssid":
			h.SSID = value
		case "channel":
			h.Channel, _ = strconv.Atoi(value)
		case "wpa":
			if value != "" && value != "0" {
				h.Security = "WPA2"
			}
		}
	}
	if h.Security == "" {
		h.Security = "开放"
	}
	return h, nil
}

// fillConn 从 nmcli connection show <name> 提取 ssid/mode/security/channel
func (s *Service) fillConn(h *Hotspot, name string) {
	out, err := run("nmcli", "-t", "connection", "show", name)
	if err != nil {
		return
	}
	kv := parseKV(out)
	if ssid := kv["802-11-wireless.ssid"]; ssid != "" {
		h.SSID = strings.Trim(ssid, "\"")
	}
	if mode := kv["802-11-wireless.mode"]; mode != "" {
		h.Mode = mode
	}
	if sec := kv["802-11-wireless-security.key-mgmt"]; sec != "" {
		switch sec {
		case "wpa-psk":
			h.Security = "WPA2"
		case "sae":
			h.Security = "WPA3"
		default:
			h.Security = sec
		}
	}
	if ch := kv["802-11-wireless.channel"]; ch != "" {
		if n, err := strconv.Atoi(ch); err == nil {
			h.Channel = n
		}
	}
}

// Start 启用热点连接（假设连接已存在）。若无则用 ssid/password 创建。
func (s *Service) Start(ssid, password string) error {
	if s.manager == managerHostapd {
		if ssid != "" || password != "" {
			return errors.New("当前热点配置由 hostapd 固定管理，请在设备上修改热点配置")
		}
		_, err := run("systemctl", "start", hostapdService)
		return err
	}
	if ssid == "" {
		return errors.New("ssid 不能为空")
	}
	args := []string{
		"device", "wifi", "hotspot",
		"ifname", s.iface,
		"ssid", ssid,
	}
	if password != "" {
		if len(password) < 8 {
			return errors.New("WPA2 密码至少 8 位")
		}
		args = append(args, "password", password)
	}
	_, err := run("nmcli", args...)
	return err
}

// Stop 停用热点连接。
func (s *Service) Stop() error {
	if s.manager == managerHostapd {
		_, err := run("systemctl", "stop", hostapdService)
		return err
	}
	h, err := s.Status()
	if err != nil {
		return err
	}
	if h.ConnName == "" {
		return errors.New("没有活跃的热点连接")
	}
	_, err = run("nmcli", "connection", "down", h.ConnName)
	return err
}

// Restart 重启热点。
func (s *Service) Restart() error {
	if s.manager == managerHostapd {
		_, err := run("systemctl", "restart", hostapdService)
		return err
	}
	h, err := s.Status()
	if err != nil {
		return err
	}
	if h.ConnName == "" {
		return errors.New("没有热点连接可重启")
	}
	if err := s.Stop(); err != nil {
		return err
	}
	_, err = run("nmcli", "connection", "up", h.ConnName)
	return err
}

func serviceActive(name string) bool {
	return exec.Command("systemctl", "is-active", "--quiet", name).Run() == nil
}

// ConnectedDevice 表示一个已连接的 WiFi 设备。
type ConnectedDevice struct {
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Hostname  string `json:"hostname"`
	Connected string `json:"connected"` // 连接时长（秒）
	RXBytes   int64  `json:"rxBytes"`
	TXBytes   int64  `json:"txBytes"`
}

// Devices 返回通过 iw dev <iface> station dump 读到的已连接设备。
// IP/hostname 来自 dhcp 租约文件（dnsmasq.leases 或 NetworkManager 内置 DHCP）。
func (s *Service) Devices() ([]ConnectedDevice, error) {
	out, err := run("iw", "dev", s.iface, "station", "dump")
	if err != nil {
		return nil, err
	}
	macs := parseStationMacs(out)
	if len(macs) == 0 {
		return []ConnectedDevice{}, nil
	}
	leases := s.readLeases()
	var devices []ConnectedDevice
	for _, mac := range macs {
		d := ConnectedDevice{MAC: mac}
		if lease, ok := leases[mac]; ok {
			d.IP = lease.IP
			d.Hostname = lease.Hostname
		}
		devices = append(devices, d)
	}
	return devices, nil
}

// KickDevice 断开指定 MAC 的当前 WiFi 连接。设备知道密码时可能会重新连接。
func (s *Service) KickDevice(mac string) error {
	mac, err := normalizeMAC(mac)
	if err != nil {
		return err
	}
	_, err = run("iw", "dev", s.iface, "station", "del", mac)
	return err
}

// ifaceIP 返回 iface 的 IPv4。
func (s *Service) ifaceIP() string {
	out, err := run("ip", "-4", "-o", "addr", "show", s.iface)
	if err != nil {
		return ""
	}
	// 形如: 11: wlan0    inet 192.168.99.1/24 brd ...
	re := regexp.MustCompile(`inet (\d+\.\d+\.\d+\.\d+)`)
	m := re.FindStringSubmatch(out)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

// run 执行命令并返回 stdout。
func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.Output()
	if err != nil {
		// nmcli 失败时 stderr 有具体原因
		if ee, ok := err.(*exec.ExitError); ok {
			return "", errors.New(name + ": " + string(ee.Stderr))
		}
		return "", err
	}
	return string(out), nil
}

// parseKV 解析 nmcli -t connection show 的 KEY:VALUE 输出。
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

// parseStationMacs 从 iw station dump 中提取 MAC 地址。
func parseStationMacs(out string) []string {
	var macs []string
	re := regexp.MustCompile(`Station ([0-9a-fA-F:]{17})`)
	for _, m := range re.FindAllStringSubmatch(out, -1) {
		if len(m) >= 2 {
			macs = append(macs, strings.ToLower(m[1]))
		}
	}
	return macs
}

func normalizeMAC(mac string) (string, error) {
	mac = strings.ToLower(strings.TrimSpace(mac))
	re := regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
	if !re.MatchString(mac) {
		return "", errors.New("无效的 MAC 地址")
	}
	return mac, nil
}
