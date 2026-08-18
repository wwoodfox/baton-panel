// Package wificalling observes Wi-Fi Calling network evidence without
// intercepting or decoding the encrypted IPsec tunnel.
package wificalling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxEventHistory       = 500
	sustainedTrafficAfter = 10 * time.Second
	sustainedEventEvery   = time.Minute
)

type Config struct {
	ConntrackFile string
	EventFile     string
	WiFiInterface string
	MihomoAPI     string
	ClientCIDR    string // Optional override for tests and non-standard hotspots.
	PollInterval  time.Duration
}

func DefaultConfig(wifiInterface string) Config {
	if wifiInterface == "" {
		wifiInterface = "wlan0"
	}
	return Config{
		ConntrackFile: "/proc/net/nf_conntrack",
		EventFile:     "/etc/baton-panel/wificalling-events.json",
		WiFiInterface: wifiInterface,
		MihomoAPI:     "http://127.0.0.1:9090",
		PollInterval:  2 * time.Second,
	}
}

// Device is a router-side view of one observed IKE/IPsec session.
type Device struct {
	IP            string    `json:"ip"`
	Endpoint      string    `json:"endpoint"`
	EPDGHost      string    `json:"epdg_host,omitempty"`
	EPDGAddress   string    `json:"epdg_address,omitempty"`
	ProxyNode     string    `json:"proxy_node,omitempty"`
	State         string    `json:"state"`
	IKESeen       bool      `json:"ike_seen"`
	NATTSeen      bool      `json:"nat_t_seen"`
	Assured       bool      `json:"assured"`
	BytesSent     uint64    `json:"bytes_sent"`
	BytesReceived uint64    `json:"bytes_received"`
	DeltaSent     uint64    `json:"delta_sent"`
	DeltaReceived uint64    `json:"delta_received"`
	LastActivity  time.Time `json:"last_activity"`
}

type Status struct {
	Devices []Device      `json:"devices"`
	Health  MonitorHealth `json:"health"`
}

type MonitorHealth struct {
	MihomoAPIReachable bool   `json:"mihomo_api_reachable"`
	ActiveEPDGHosts    int    `json:"active_epdg_hosts"`
	Attribution        string `json:"attribution"`
}

// Event is a durable state-transition record. It contains only transport
// metadata, never packet payloads, IMS messages, phone numbers, or call audio.
type Event struct {
	At              time.Time `json:"at"`
	IP              string    `json:"ip"`
	Endpoint        string    `json:"endpoint"`
	EPDGHost        string    `json:"epdg_host,omitempty"`
	EPDGAddress     string    `json:"epdg_address,omitempty"`
	ProxyNode       string    `json:"proxy_node,omitempty"`
	State           string    `json:"state"`
	Kind            string    `json:"kind"`
	Activity        string    `json:"activity,omitempty"`
	BytesSent       uint64    `json:"bytes_sent,omitempty"`
	BytesReceived   uint64    `json:"bytes_received,omitempty"`
	DurationSeconds int64     `json:"duration_seconds,omitempty"`
}

type Service struct {
	cfg Config

	mu               sync.Mutex
	events           []Event
	last             map[string]Device
	sessionStarted   map[string]time.Time
	trafficStarted   map[string]time.Time
	lastTrafficEvent map[string]time.Time
	primed           bool
}

func New(cfg Config) (*Service, error) {
	if cfg.ConntrackFile == "" {
		cfg.ConntrackFile = "/proc/net/nf_conntrack"
	}
	if cfg.EventFile == "" {
		cfg.EventFile = "/etc/baton-panel/wificalling-events.json"
	}
	if cfg.WiFiInterface == "" {
		cfg.WiFiInterface = "wlan0"
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	s := &Service{
		cfg:              cfg,
		last:             make(map[string]Device),
		sessionStarted:   make(map[string]time.Time),
		trafficStarted:   make(map[string]time.Time),
		lastTrafficEvent: make(map[string]time.Time),
	}
	if err := s.loadEvents(); err != nil {
		return nil, err
	}
	return s, nil
}

// Run continually observes the conntrack table. It only reads kernel state.
func (s *Service) Run(ctx context.Context) {
	s.poll()
	ticker := time.NewTicker(s.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.poll()
		}
	}
}

func (s *Service) Status() (Status, error) {
	status, err := s.snapshot()
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range status.Devices {
		if device, found := s.last[deviceKey(status.Devices[index])]; found {
			status.Devices[index].DeltaSent = device.DeltaSent
			status.Devices[index].DeltaReceived = device.DeltaReceived
			status.Devices[index].LastActivity = device.LastActivity
		}
	}
	return status, nil
}

func (s *Service) Events() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event{}, s.events...)
}

func (s *Service) ClearEvents() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := len(s.events)
	previous := s.events
	s.events = nil
	if err := s.saveEventsLocked(); err != nil {
		s.events = previous
		return 0, err
	}
	return count, nil
}

func (s *Service) poll() {
	status, err := s.snapshot()
	if err != nil {
		return
	}
	s.observe(status)
}

func (s *Service) snapshot() (Status, error) {
	networks, err := s.clientNetworks()
	if err != nil {
		return Status{}, err
	}
	data, err := os.ReadFile(s.cfg.ConntrackFile)
	if err != nil {
		return Status{}, fmt.Errorf("读取连接跟踪失败: %w", err)
	}
	byClient := make(map[string]*Device)
	upstream := s.upstreamStatus()
	now := time.Now().UTC()
	for _, line := range strings.Split(string(data), "\n") {
		flow, ok := parseFlow(line)
		if !ok || (flow.DestinationPort != 500 && flow.DestinationPort != 4500) || !inNetworks(flow.Source, networks) {
			continue
		}
		device := byClient[flow.Source]
		if device == nil {
			device = &Device{IP: flow.Source, Endpoint: flow.Destination, LastActivity: now}
			byClient[flow.Source] = device
		}
		if flow.DestinationPort == 500 {
			device.IKESeen = true
		}
		if flow.DestinationPort == 4500 {
			device.NATTSeen = true
			device.Endpoint = flow.Destination
			device.Assured = device.Assured || flow.Assured
		}
	}
	devices := make([]Device, 0, len(byClient))
	for _, device := range byClient {
		switch {
		case device.NATTSeen && device.Assured:
			device.State = "tunnel_active"
		case device.NATTSeen:
			device.State = "nat_t_seen"
		default:
			device.State = "negotiating"
		}
		if device.NATTSeen && len(byClient) == 1 && upstream.Target != nil {
			device.EPDGHost = upstream.Target.Host
			device.EPDGAddress = upstream.Target.Address
			device.ProxyNode = upstream.Target.ProxyNode
			device.BytesSent = upstream.Target.BytesSent
			device.BytesReceived = upstream.Target.BytesReceived
		}
		devices = append(devices, *device)
	}
	sortDevices(devices)
	attribution := "no_active_epdg"
	if upstream.Target != nil && len(byClient) == 1 {
		attribution = "matched"
	} else if upstream.ActiveEPDGHosts > 0 {
		attribution = "ambiguous"
	}
	return Status{Devices: devices, Health: MonitorHealth{MihomoAPIReachable: upstream.Reachable, ActiveEPDGHosts: upstream.ActiveEPDGHosts, Attribution: attribution}}, nil
}

func (s *Service) observe(status Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := make(map[string]Device, len(status.Devices))
	for _, device := range status.Devices {
		key := deviceKey(device)
		current[key] = device
	}
	now := time.Now().UTC()
	if !s.primed {
		for _, device := range status.Devices {
			key := deviceKey(device)
			device.LastActivity = now
			current[key] = device
			s.sessionStarted[key] = now
			s.events = append([]Event{s.event(now, device, "observed", "observed", 0)}, s.events...)
		}
		s.last = current
		s.primed = true
		if len(s.events) > maxEventHistory {
			s.events = s.events[:maxEventHistory]
		}
		if len(status.Devices) > 0 {
			_ = s.saveEventsLocked()
		}
		return
	}

	changed := false
	for key, device := range current {
		previous, found := s.last[key]
		if !found {
			device.LastActivity = now
			current[key] = device
			s.sessionStarted[key] = now
			s.events = append([]Event{s.event(now, device, "detected", "handshake_started", 0)}, s.events...)
			changed = true
			continue
		}
		device.DeltaSent = counterDelta(device.BytesSent, previous.BytesSent)
		device.DeltaReceived = counterDelta(device.BytesReceived, previous.BytesReceived)
		if device.DeltaSent+device.DeltaReceived > 0 {
			device.LastActivity = now
		} else {
			device.LastActivity = previous.LastActivity
		}
		current[key] = device
		if previous.State != device.State {
			activity := "state_changed"
			if device.State == "tunnel_active" {
				activity = "handshake_succeeded"
			}
			s.events = append([]Event{s.event(now, device, "state_changed", activity, 0)}, s.events...)
			changed = true
		}
		if device.State == "tunnel_active" && device.DeltaSent > 0 && device.DeltaReceived > 0 {
			if s.trafficStarted[key].IsZero() {
				s.trafficStarted[key] = now
			} else if now.Sub(s.trafficStarted[key]) >= sustainedTrafficAfter && now.Sub(s.lastTrafficEvent[key]) >= sustainedEventEvery {
				s.events = append([]Event{s.event(now, device, "activity", "sustained_traffic", 0)}, s.events...)
				s.lastTrafficEvent[key] = now
				changed = true
			}
		} else {
			delete(s.trafficStarted, key)
		}
	}
	for key, device := range s.last {
		if _, found := current[key]; !found {
			activity := "session_ended"
			if device.State != "tunnel_active" {
				activity = "handshake_failed"
			}
			duration := int64(0)
			if started := s.sessionStarted[key]; !started.IsZero() {
				duration = int64(now.Sub(started).Round(time.Second).Seconds())
			}
			s.events = append([]Event{s.event(now, device, "ended", activity, duration)}, s.events...)
			delete(s.sessionStarted, key)
			delete(s.trafficStarted, key)
			delete(s.lastTrafficEvent, key)
			changed = true
		}
	}
	s.last = current
	if len(s.events) > maxEventHistory {
		s.events = s.events[:maxEventHistory]
		changed = true
	}
	if changed {
		_ = s.saveEventsLocked()
	}
}

func (s *Service) event(at time.Time, device Device, kind, activity string, durationSeconds int64) Event {
	return Event{
		At:              at,
		IP:              device.IP,
		Endpoint:        device.Endpoint,
		EPDGHost:        device.EPDGHost,
		EPDGAddress:     device.EPDGAddress,
		ProxyNode:       device.ProxyNode,
		State:           device.State,
		Kind:            kind,
		Activity:        activity,
		BytesSent:       device.DeltaSent,
		BytesReceived:   device.DeltaReceived,
		DurationSeconds: durationSeconds,
	}
}

func counterDelta(current, previous uint64) uint64 {
	if current >= previous {
		return current - previous
	}
	return current
}

func (s *Service) clientNetworks() ([]*net.IPNet, error) {
	if s.cfg.ClientCIDR != "" {
		_, network, err := net.ParseCIDR(s.cfg.ClientCIDR)
		if err != nil {
			return nil, fmt.Errorf("热点网段无效: %w", err)
		}
		return []*net.IPNet{network}, nil
	}
	iface, err := net.InterfaceByName(s.cfg.WiFiInterface)
	if err != nil {
		return nil, fmt.Errorf("找不到热点接口 %q: %w", s.cfg.WiFiInterface, err)
	}
	addresses, err := iface.Addrs()
	if err != nil {
		return nil, err
	}
	networks := make([]*net.IPNet, 0, len(addresses))
	for _, address := range addresses {
		ip, network, err := net.ParseCIDR(address.String())
		if err == nil && ip.To4() != nil {
			networks = append(networks, network)
		}
	}
	if len(networks) == 0 {
		return nil, errors.New("热点接口没有 IPv4 网段")
	}
	return networks, nil
}

func (s *Service) loadEvents() error {
	data, err := os.ReadFile(s.cfg.EventFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取 Wi-Fi Calling 记录失败: %w", err)
	}
	if err := json.Unmarshal(data, &s.events); err != nil {
		return fmt.Errorf("解析 Wi-Fi Calling 记录失败: %w", err)
	}
	return nil
}

func (s *Service) saveEventsLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.cfg.EventFile), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(s.events)
	if err != nil {
		return err
	}
	temporary := s.cfg.EventFile + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, s.cfg.EventFile)
}

type ePDG struct {
	Host          string
	Address       string
	ProxyNode     string
	BytesSent     uint64
	BytesReceived uint64
}

type upstreamStatus struct {
	Reachable       bool
	ActiveEPDGHosts int
	Target          *ePDG
}

type mihomoConnections struct {
	Connections []struct {
		Metadata struct {
			Network         string `json:"network"`
			Host            string `json:"host"`
			DestinationIP   string `json:"destinationIP"`
			DestinationPort string `json:"destinationPort"`
		} `json:"metadata"`
		Upload   uint64   `json:"upload"`
		Download uint64   `json:"download"`
		Chains   []string `json:"chains"`
	} `json:"connections"`
}

// upstreamStatus reads mihomo's loopback-only status API. A TUN fake address
// cannot be resolved from conntrack, so upstream metadata is attributed only
// when exactly one ePDG host and one hotspot client are active.
func (s *Service) upstreamStatus() upstreamStatus {
	result := upstreamStatus{}
	if s.cfg.MihomoAPI == "" {
		return result
	}
	request, err := http.NewRequest(http.MethodGet, strings.TrimRight(s.cfg.MihomoAPI, "/")+"/connections", nil)
	if err != nil {
		return result
	}
	response, err := (&http.Client{Timeout: time.Second}).Do(request)
	if err != nil {
		return result
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return result
	}
	result.Reachable = true
	var payload mihomoConnections
	if json.NewDecoder(response.Body).Decode(&payload) != nil {
		return result
	}
	targets := make(map[string]*ePDG)
	addressesByHost := make(map[string]map[string]struct{})
	for _, connection := range payload.Connections {
		metadata := connection.Metadata
		if !strings.EqualFold(metadata.Network, "udp") || (metadata.DestinationPort != "500" && metadata.DestinationPort != "4500") || !strings.HasPrefix(strings.ToLower(metadata.Host), "epdg.") {
			continue
		}
		if addressesByHost[metadata.Host] == nil {
			addressesByHost[metadata.Host] = make(map[string]struct{})
			targets[metadata.Host] = &ePDG{Host: metadata.Host}
		}
		if metadata.DestinationIP != "" {
			addressesByHost[metadata.Host][metadata.DestinationIP] = struct{}{}
		}
		target := targets[metadata.Host]
		target.BytesSent += connection.Upload
		target.BytesReceived += connection.Download
		if target.ProxyNode == "" && len(connection.Chains) > 0 {
			target.ProxyNode = connection.Chains[0]
		}
	}
	result.ActiveEPDGHosts = len(addressesByHost)
	if len(addressesByHost) != 1 {
		return result
	}
	for host, addresses := range addressesByHost {
		values := make([]string, 0, len(addresses))
		for address := range addresses {
			values = append(values, address)
		}
		sort.Strings(values)
		targets[host].Address = strings.Join(values, ", ")
		result.Target = targets[host]
		return result
	}
	return result
}

type flow struct {
	Source          string
	Destination     string
	DestinationPort int
	Assured         bool
}

func parseFlow(line string) (flow, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 || !contains(fields, "udp") {
		return flow{}, false
	}
	var result flow
	for _, field := range fields {
		switch {
		case strings.HasPrefix(field, "src=") && result.Source == "":
			result.Source = strings.TrimPrefix(field, "src=")
		case strings.HasPrefix(field, "dst=") && result.Destination == "":
			result.Destination = strings.TrimPrefix(field, "dst=")
		case strings.HasPrefix(field, "dport=") && result.DestinationPort == 0:
			result.DestinationPort, _ = strconv.Atoi(strings.TrimPrefix(field, "dport="))
		case field == "[ASSURED]":
			result.Assured = true
		}
	}
	return result, result.Source != "" && result.Destination != "" && result.DestinationPort != 0
}

func contains(fields []string, target string) bool {
	for _, field := range fields {
		if field == target {
			return true
		}
	}
	return false
}

func inNetworks(address string, networks []*net.IPNet) bool {
	ip := net.ParseIP(address)
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func deviceKey(device Device) string {
	return device.IP + "|" + device.Endpoint
}

func sortDevices(devices []Device) {
	sort.Slice(devices, func(left, right int) bool { return devices[left].IP < devices[right].IP })
}
