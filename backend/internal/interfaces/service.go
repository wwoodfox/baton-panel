package interfaces

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type runner func(name string, args ...string) ([]byte, error)

// Service 只读采集网络接口和 USB 设备信息。
type Service struct {
	netRoot string
	usbRoot string
	run     runner
}

type Option func(*Service)

func NewService(opts ...Option) *Service {
	s := &Service{
		netRoot: "/sys/class/net",
		usbRoot: "/sys/bus/usb/devices",
		run: func(name string, args ...string) ([]byte, error) {
			return exec.Command(name, args...).Output()
		},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func WithNetRoot(root string) Option {
	return func(s *Service) { s.netRoot = root }
}

func WithUSBRoot(root string) Option {
	return func(s *Service) { s.usbRoot = root }
}

func WithRunner(run runner) Option {
	return func(s *Service) { s.run = run }
}

type Snapshot struct {
	Network []NetworkInterface `json:"network"`
	USB     []USBDevice        `json:"usb"`
}

type NetworkInterface struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	OperState    string   `json:"operState"`
	Up           bool     `json:"up"`
	Carrier      bool     `json:"carrier"`
	DefaultRoute bool     `json:"defaultRoute"`
	MAC          string   `json:"mac"`
	MTU          int      `json:"mtu"`
	IPv4         []string `json:"ipv4"`
	IPv6         []string `json:"ipv6"`
	RXBytes      uint64   `json:"rxBytes"`
	TXBytes      uint64   `json:"txBytes"`
}

type USBDevice struct {
	Path         string `json:"path"`
	Bus          string `json:"bus"`
	Device       string `json:"device"`
	VendorID     string `json:"vendorId"`
	ProductID    string `json:"productId"`
	Manufacturer string `json:"manufacturer"`
	Product      string `json:"product"`
	Driver       string `json:"driver"`
}

func (s *Service) Snapshot() (Snapshot, error) {
	network, err := s.Network()
	if err != nil {
		return Snapshot{}, err
	}
	usb, err := s.USB()
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Network: network, USB: usb}, nil
}

func (s *Service) Network() ([]NetworkInterface, error) {
	entries, err := os.ReadDir(s.netRoot)
	if err != nil {
		return nil, err
	}
	addresses := s.ipAddresses()
	defaultRoutes := s.defaultRoutes()
	out := make([]NetworkInterface, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(s.netRoot, name)
		operState := readTrim(filepath.Join(dir, "operstate"))
		rx, _ := strconv.ParseUint(readTrim(filepath.Join(dir, "statistics", "rx_bytes")), 10, 64)
		tx, _ := strconv.ParseUint(readTrim(filepath.Join(dir, "statistics", "tx_bytes")), 10, 64)
		mtu, _ := strconv.Atoi(readTrim(filepath.Join(dir, "mtu")))
		item := NetworkInterface{
			Name:         name,
			Type:         classifyNetworkType(name),
			OperState:    operState,
			Up:           operState == "up",
			Carrier:      readTrim(filepath.Join(dir, "carrier")) == "1",
			DefaultRoute: defaultRoutes[name],
			MAC:          readTrim(filepath.Join(dir, "address")),
			MTU:          mtu,
			IPv4:         addresses[name].ipv4,
			IPv6:         addresses[name].ipv6,
			RXBytes:      rx,
			TXBytes:      tx,
		}
		if item.IPv4 == nil {
			item.IPv4 = []string{}
		}
		if item.IPv6 == nil {
			item.IPv6 = []string{}
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Type == "loopback" && out[j].Type != "loopback" {
			return false
		}
		if out[i].Type != "loopback" && out[j].Type == "loopback" {
			return true
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (s *Service) USB() ([]USBDevice, error) {
	entries, err := os.ReadDir(s.usbRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return []USBDevice{}, nil
		}
		return nil, err
	}
	out := make([]USBDevice, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(s.usbRoot, entry.Name())
		vendorID := readTrim(filepath.Join(dir, "idVendor"))
		productID := readTrim(filepath.Join(dir, "idProduct"))
		if vendorID == "" || productID == "" {
			continue
		}
		out = append(out, USBDevice{
			Path:         entry.Name(),
			Bus:          readTrim(filepath.Join(dir, "busnum")),
			Device:       readTrim(filepath.Join(dir, "devnum")),
			VendorID:     vendorID,
			ProductID:    productID,
			Manufacturer: readTrim(filepath.Join(dir, "manufacturer")),
			Product:      readTrim(filepath.Join(dir, "product")),
			Driver:       readDriver(filepath.Join(dir, "driver")),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Bus != out[j].Bus {
			return out[i].Bus < out[j].Bus
		}
		if out[i].Device != out[j].Device {
			return out[i].Device < out[j].Device
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

type ifaceAddresses struct {
	ipv4 []string
	ipv6 []string
}

func (s *Service) ipAddresses() map[string]ifaceAddresses {
	data, err := s.run("ip", "-j", "addr", "show")
	if err != nil {
		return map[string]ifaceAddresses{}
	}
	var parsed []struct {
		IfName   string `json:"ifname"`
		AddrInfo []struct {
			Family    string `json:"family"`
			Local     string `json:"local"`
			PrefixLen int    `json:"prefixlen"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return map[string]ifaceAddresses{}
	}
	out := make(map[string]ifaceAddresses, len(parsed))
	for _, iface := range parsed {
		addr := out[iface.IfName]
		for _, info := range iface.AddrInfo {
			if info.Local == "" {
				continue
			}
			cidr := info.Local
			if info.PrefixLen > 0 {
				cidr += "/" + strconv.Itoa(info.PrefixLen)
			}
			switch info.Family {
			case "inet":
				addr.ipv4 = append(addr.ipv4, cidr)
			case "inet6":
				addr.ipv6 = append(addr.ipv6, cidr)
			}
		}
		out[iface.IfName] = addr
	}
	return out
}

func (s *Service) defaultRoutes() map[string]bool {
	data, err := s.run("ip", "route", "show", "default")
	if err != nil {
		return map[string]bool{}
	}
	out := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "dev" {
				out[fields[i+1]] = true
				break
			}
		}
	}
	return out
}

func classifyNetworkType(name string) string {
	switch {
	case name == "lo":
		return "loopback"
	case strings.HasPrefix(name, "wl") || strings.HasPrefix(name, "wlan"):
		return "wifi"
	case strings.HasPrefix(name, "wwan") || strings.HasPrefix(name, "rmnet") || strings.HasPrefix(name, "usb"):
		return "cellular"
	case strings.HasPrefix(name, "en") || strings.HasPrefix(name, "eth"):
		return "ethernet"
	default:
		return "unknown"
	}
}

func readTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func readDriver(path string) string {
	target, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	return filepath.Base(target)
}
