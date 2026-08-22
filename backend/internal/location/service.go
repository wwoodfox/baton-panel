package location

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const managedDNSConfig = "baton-location.conf"

const maxEventHistory = 500

var appleLocationHostnames = []string{
	"gs-loc.apple.com",
	"gs-loc-cn.apple.com",
	"gsp-ssl.ls.apple.com",
	"bluedot.is.autonavi.com",
	"bluedot.is.autonavi.com.gds.alibabadns.com",
}

var appleLocationHosts = func() map[string]bool {
	hosts := make(map[string]bool, len(appleLocationHostnames))
	for _, host := range appleLocationHostnames {
		hosts[host] = true
	}
	return hosts
}()

// Settings are persisted separately so changing a location does not require a
// panel restart. Coordinates use WGS84, which is what Apple's endpoint expects.
type Settings struct {
	Enabled      bool    `json:"enabled"`
	Name         string  `json:"name"`
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	Accuracy     int     `json:"accuracy"`
	RandomRadius float64 `json:"random_radius"`
}

type Status struct {
	Settings
	HotspotIP     string `json:"hotspot_ip"`
	CertificateOK bool   `json:"certificate_ok"`
	DNSConfigured bool   `json:"dns_configured"`
	Listening     bool   `json:"listening"`
}

// Event records a location request handled by the proxy. The requested
// location is saved with the result so later changes to settings do not alter
// historical records.
type Event struct {
	At               time.Time `json:"at"`
	ClientIP         string    `json:"client_ip"`
	Host             string    `json:"host"`
	TargetName       string    `json:"target_name"`
	Latitude         float64   `json:"latitude"`
	Longitude        float64   `json:"longitude"`
	LocationsPatched int       `json:"locations_patched"`
	Result           string    `json:"result"`
	Error            string    `json:"error,omitempty"`
}

type Config struct {
	StateFile        string
	EventFile        string
	CertificateFile  string
	KeyFile          string
	DNSConfigDir     string
	DNSService       string
	DNSPIDFile       string
	DNSReloadCommand string
	DNSReloadArgs    []string
	WiFiInterface    string
	ListenAddr       string
	UpstreamDNS      string
}

func DefaultConfig(wifiInterface string) Config {
	if wifiInterface == "" {
		wifiInterface = "wlan0"
	}
	return Config{
		StateFile:       "/etc/baton-panel/location.json",
		EventFile:       "/etc/baton-panel/location-events.json",
		CertificateFile: "/etc/baton-panel/location-ca.pem",
		KeyFile:         "/etc/baton-panel/location-ca-key.pem",
		// NetworkManager starts the hotspot dnsmasq instance with this
		// directory as --conf-dir, rather than the standalone dnsmasq.service.
		DNSConfigDir:  "/etc/NetworkManager/dnsmasq-shared.d",
		DNSPIDFile:    "/run/nm-dnsmasq-" + wifiInterface + ".pid",
		WiFiInterface: wifiInterface,
		ListenAddr:    ":443",
		UpstreamDNS:   "223.5.5.5:53",
	}
}

type Service struct {
	cfg Config

	mu       sync.Mutex
	settings Settings
	events   []Event
	listener net.Listener
	server   *http.Server
	caCert   *x509.Certificate
	caKey    *rsa.PrivateKey
	leafs    map[string]*tlsCertificate
}

// tlsCertificate keeps certificate construction details out of request code.
type tlsCertificate struct {
	certificate tls.Certificate
	created     time.Time
}

func New(cfg Config) (*Service, error) {
	if cfg.WiFiInterface == "" {
		cfg.WiFiInterface = "wlan0"
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":443"
	}
	if cfg.UpstreamDNS == "" {
		cfg.UpstreamDNS = "223.5.5.5:53"
	}
	if cfg.EventFile == "" {
		cfg.EventFile = cfg.StateFile + ".events"
	}
	s := &Service{cfg: cfg, leafs: make(map[string]*tlsCertificate)}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Events returns newest-first request records.
func (s *Service) Events() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event{}, s.events...)
}

// ClearEvents removes all saved request records.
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

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := Status{Settings: s.settings, Listening: s.listener != nil}
	status.HotspotIP, _ = hotspotIP(s.cfg.WiFiInterface)
	_, certErr := os.Stat(s.cfg.CertificateFile)
	_, keyErr := os.Stat(s.cfg.KeyFile)
	status.CertificateOK = certErr == nil && keyErr == nil
	_, dnsErr := os.Stat(s.dnsConfigPath())
	status.DNSConfigured = dnsErr == nil
	return status
}

func (s *Service) Update(settings Settings) (Status, error) {
	settings.Name = strings.TrimSpace(settings.Name)
	if err := validateSettings(settings); err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	wasEnabled := s.settings.Enabled
	settings.Enabled = wasEnabled
	s.settings = settings
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		return Status{}, err
	}
	return s.Status(), nil
}

func (s *Service) SetEnabled(ctx context.Context, enabled bool) (Status, error) {
	s.mu.Lock()
	if s.settings.Enabled == enabled {
		s.mu.Unlock()
		return s.Status(), nil
	}
	if enabled {
		if err := validateSettings(s.settings); err != nil {
			s.mu.Unlock()
			return Status{}, err
		}
		if err := s.startLocked(); err != nil {
			s.mu.Unlock()
			return Status{}, err
		}
		if err := s.writeDNSConfigLocked(); err != nil {
			s.stopLocked(context.Background())
			s.mu.Unlock()
			return Status{}, err
		}
		if err := s.reloadDNS(ctx); err != nil {
			_ = os.Remove(s.dnsConfigPath())
			_ = s.reloadDNS(context.Background())
			s.stopLocked(context.Background())
			s.mu.Unlock()
			return Status{}, fmt.Errorf("DNS 规则未生效: %w", err)
		}
	} else {
		if err := os.Remove(s.dnsConfigPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.mu.Unlock()
			return Status{}, fmt.Errorf("移除 DNS 规则失败: %w", err)
		}
		if err := s.reloadDNS(ctx); err != nil {
			s.mu.Unlock()
			return Status{}, fmt.Errorf("恢复 DNS 服务失败: %w", err)
		}
		s.stopLocked(ctx)
	}
	s.settings.Enabled = enabled
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		return Status{}, err
	}
	return s.Status(), nil
}

// Restore starts the saved location proxy after the panel process restarts.
// The DNS rule is persistent and is loaded by NetworkManager's dnsmasq on
// boot, so recovery only needs to restore the local TLS listener.
func (s *Service) Restore() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled {
		return nil
	}
	if err := s.startLocked(); err != nil {
		return fmt.Errorf("恢复定位代理失败: %w", err)
	}
	return nil
}

func (s *Service) CertificatePEM() ([]byte, error) {
	if err := s.ensureCA(); err != nil {
		return nil, err
	}
	return os.ReadFile(s.cfg.CertificateFile)
}

// CertificateProfile returns an iOS configuration profile containing the root
// certificate, so Safari can hand it directly to the system profile installer.
func (s *Service) CertificateProfile() ([]byte, error) {
	if err := s.ensureCA(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	certificateDER := append([]byte(nil), s.caCert.Raw...)
	s.mu.Unlock()
	certificateUUID := profileUUID(certificateDER, 0)
	configurationUUID := profileUUID(certificateDER, 1)
	profile := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>PayloadContent</key><array><dict>
<key>PayloadCertificateFileName</key><string>Baton Apple Location CA.cer</string>
<key>PayloadContent</key><data>%s</data>
<key>PayloadDescription</key><string>Allows Baton Panel to provide Apple network location responses.</string>
<key>PayloadDisplayName</key><string>Baton Apple Location CA</string>
<key>PayloadIdentifier</key><string>com.baton-panel.location.certificate</string>
<key>PayloadOrganization</key><string>Baton Panel</string>
<key>PayloadType</key><string>com.apple.security.root</string>
<key>PayloadUUID</key><string>%s</string><key>PayloadVersion</key><integer>1</integer>
</dict></array>
<key>PayloadDescription</key><string>Certificate for Baton Panel Apple network location</string>
<key>PayloadDisplayName</key><string>Baton Apple Location</string>
<key>PayloadIdentifier</key><string>com.baton-panel.location</string>
<key>PayloadOrganization</key><string>Baton Panel</string>
<key>PayloadType</key><string>Configuration</string>
<key>PayloadUUID</key><string>%s</string><key>PayloadVersion</key><integer>1</integer>
</dict></plist>`, base64.StdEncoding.EncodeToString(certificateDER), certificateUUID, configurationUUID)
	return []byte(profile), nil
}

func profileUUID(certificate []byte, purpose byte) string {
	digest := sha256.Sum256(append(certificate, purpose))
	id := digest[:16]
	id[6] = id[6]&0x0f | 0x50
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

func (s *Service) load() error {
	data, err := os.ReadFile(s.cfg.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		s.settings = Settings{Accuracy: 25}
	} else if err != nil {
		return fmt.Errorf("读取定位配置失败: %w", err)
	} else if err := json.Unmarshal(data, &s.settings); err != nil {
		return fmt.Errorf("解析定位配置失败: %w", err)
	}

	events, err := os.ReadFile(s.cfg.EventFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取定位记录失败: %w", err)
	}
	if err := json.Unmarshal(events, &s.events); err != nil {
		// Location history is optional. Preserve a corrupt file for recovery,
		// but never let it prevent the management panel from starting.
		backup := s.cfg.EventFile + ".corrupt-" + time.Now().UTC().Format("20060102T150405Z")
		_ = os.Rename(s.cfg.EventFile, backup)
		s.events = nil
		return nil
	}
	return nil
}

func (s *Service) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.cfg.StateFile), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.cfg.StateFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.cfg.StateFile)
}

func (s *Service) saveEventsLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.cfg.EventFile), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(s.events)
	if err != nil {
		return err
	}
	tmp := s.cfg.EventFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.cfg.EventFile)
}

func (s *Service) record(event Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append([]Event{event}, s.events...)
	if len(s.events) > maxEventHistory {
		s.events = s.events[:maxEventHistory]
	}
	// A record must never delay Apple's response. A later successful request
	// retries persistence if the flash storage was temporarily unavailable.
	_ = s.saveEventsLocked()
}

func (s *Service) startLocked() error {
	if s.listener != nil {
		return nil
	}
	if err := s.ensureCALocked(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("无法监听 %s: %w", s.cfg.ListenAddr, err)
	}
	server := &http.Server{
		Handler:   http.HandlerFunc(s.serveWLOC),
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: s.getCertificate},
	}
	s.listener = listener
	s.server = server
	go func() { _ = server.ServeTLS(listener, "", "") }()
	return nil
}

func (s *Service) stopLocked(ctx context.Context) {
	if s.server != nil {
		_ = s.server.Shutdown(ctx)
	}
	s.server = nil
	s.listener = nil
}

func (s *Service) dnsConfigPath() string {
	return filepath.Join(s.cfg.DNSConfigDir, managedDNSConfig)
}

func (s *Service) writeDNSConfigLocked() error {
	ip, err := hotspotIP(s.cfg.WiFiInterface)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.cfg.DNSConfigDir, 0o755); err != nil {
		return err
	}
	contents := "# Managed by baton-panel location module.\n"
	for _, host := range appleLocationHostnames {
		contents += "address=/" + host + "/" + ip + "\n"
	}
	return os.WriteFile(s.dnsConfigPath(), []byte(contents), 0o644)
}

func hotspotIP(ifaceName string) (string, error) {
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return "", fmt.Errorf("找不到热点接口 %q: %w", ifaceName, err)
	}
	addresses, err := iface.Addrs()
	if err != nil {
		return "", err
	}
	for _, address := range addresses {
		if ip, _, err := net.ParseCIDR(address.String()); err == nil && ip.To4() != nil {
			return ip.String(), nil
		}
	}
	return "", fmt.Errorf("热点接口 %q 没有 IPv4 地址", ifaceName)
}

func reloadService(ctx context.Context, service string) error {
	output, err := exec.CommandContext(ctx, "systemctl", "reload", service).CombinedOutput()
	if err != nil {
		return fmt.Errorf("重载 %s 失败: %s", service, strings.TrimSpace(string(output)))
	}
	return nil
}

func (s *Service) reloadDNS(ctx context.Context) error {
	if s.cfg.DNSReloadCommand != "" {
		output, err := exec.CommandContext(ctx, s.cfg.DNSReloadCommand, s.cfg.DNSReloadArgs...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("重载热点 DNS 配置失败: %s", strings.TrimSpace(string(output)))
		}
		return nil
	}
	if s.cfg.DNSPIDFile == "" {
		return reloadService(ctx, s.cfg.DNSService)
	}
	data, err := os.ReadFile(s.cfg.DNSPIDFile)
	if err != nil {
		return fmt.Errorf("读取热点 DNS 进程失败: %w", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid < 1 {
		return fmt.Errorf("热点 DNS PID 无效: %q", strings.TrimSpace(string(data)))
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("查找热点 DNS 进程失败: %w", err)
	}
	if err := process.Signal(syscall.SIGHUP); err != nil {
		return fmt.Errorf("重载热点 DNS 配置失败: %w", err)
	}
	return nil
}

func validateSettings(settings Settings) error {
	if len(settings.Name) > 64 {
		return errors.New("位置名称最多 64 个字符")
	}
	if math.IsNaN(settings.Latitude) || math.IsInf(settings.Latitude, 0) || settings.Latitude < -90 || settings.Latitude > 90 {
		return errors.New("纬度必须在 -90 到 90 之间")
	}
	if math.IsNaN(settings.Longitude) || math.IsInf(settings.Longitude, 0) || settings.Longitude < -180 || settings.Longitude > 180 {
		return errors.New("经度必须在 -180 到 180 之间")
	}
	if settings.Accuracy < 1 || settings.Accuracy > 10000 {
		return errors.New("定位精度必须在 1 到 10000 米之间")
	}
	if math.IsNaN(settings.RandomRadius) || math.IsInf(settings.RandomRadius, 0) || settings.RandomRadius < 0 || settings.RandomRadius > 10000 {
		return errors.New("随机半径必须在 0 到 10000 米之间")
	}
	return nil
}

func (s *Service) ensureCA() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureCALocked()
}

func (s *Service) ensureCALocked() error {
	if s.caCert != nil && s.caKey != nil {
		return nil
	}
	if certificate, key, err := loadCA(s.cfg.CertificateFile, s.cfg.KeyFile); err == nil {
		s.caCert, s.caKey = certificate, key
		return nil
	}
	certificate, key, certPEM, keyPEM, err := createCA()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.cfg.CertificateFile), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(s.cfg.CertificateFile, certPEM, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(s.cfg.KeyFile, keyPEM, 0o600); err != nil {
		return err
	}
	s.caCert, s.caKey = certificate, key
	return nil
}

func (s *Service) getCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	host := strings.ToLower(strings.TrimSuffix(hello.ServerName, "."))
	if !appleLocationHosts[host] {
		return nil, fmt.Errorf("不支持的定位域名 %q", host)
	}
	if err := s.ensureCA(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if leaf := s.leafs[host]; leaf != nil && time.Since(leaf.created) < 12*time.Hour {
		return &leaf.certificate, nil
	}
	leaf, err := createLeaf(host, s.caCert, s.caKey)
	if err != nil {
		return nil, err
	}
	s.leafs[host] = &tlsCertificate{certificate: leaf, created: time.Now()}
	return &leaf, nil
}

func (s *Service) serveWLOC(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(strings.TrimSuffix(strings.Split(r.Host, ":")[0], "."))
	if !appleLocationHosts[host] || r.URL.Path != "/clls/wloc" {
		http.NotFound(w, r)
		return
	}

	s.mu.Lock()
	settings := s.settings
	s.mu.Unlock()
	if !settings.Enabled {
		s.recordEvent(r, host, settings, "disabled", 0, "定位模块未启用")
		http.Error(w, "location module is disabled", http.StatusServiceUnavailable)
		return
	}

	request := r.Clone(r.Context())
	request.URL.Scheme = "https"
	request.URL.Host = host
	request.Host = host
	request.RequestURI = ""
	request.Header.Del("Accept-Encoding")
	request.Header.Set("Accept-Encoding", "identity")
	response, err := s.upstreamClient(host).Do(request)
	if err != nil {
		s.recordEvent(r, host, settings, "upstream_error", 0, err.Error())
		http.Error(w, "Apple location upstream unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		s.recordEvent(r, host, settings, "read_error", 0, err.Error())
		http.Error(w, "读取 Apple 定位响应失败", http.StatusBadGateway)
		return
	}
	wasGzip := strings.EqualFold(response.Header.Get("Content-Encoding"), "gzip")
	decoded := !wasGzip
	if wasGzip {
		gzipReader, gzipErr := gzip.NewReader(bytes.NewReader(body))
		if gzipErr == nil {
			body, err = io.ReadAll(io.LimitReader(gzipReader, 2<<20))
			_ = gzipReader.Close()
			decoded = err == nil
		}
	}
	result, patchErr, patchedCount := "passthrough", "", 0
	if decoded {
		if patched, count, err := patchWLOC(body, randomize(settings)); err == nil {
			body, patchedCount, result = patched, count, "patched"
		} else {
			patchErr = err.Error()
		}
	} else {
		patchErr = "Apple 响应无法解压"
	}
	s.recordEvent(r, host, settings, result, patchedCount, patchErr)
	for key, values := range response.Header {
		if key == "Content-Length" || key == "Transfer-Encoding" || (key == "Content-Encoding" && decoded) {
			continue
		}
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(body)
}

func (s *Service) recordEvent(r *http.Request, host string, settings Settings, result string, patchedCount int, eventError string) {
	clientIP, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		clientIP = r.RemoteAddr
	}
	s.record(Event{
		At:               time.Now().UTC(),
		ClientIP:         clientIP,
		Host:             host,
		TargetName:       settings.Name,
		Latitude:         settings.Latitude,
		Longitude:        settings.Longitude,
		LocationsPatched: patchedCount,
		Result:           result,
		Error:            eventError,
	})
}

func (s *Service) upstreamClient(host string) *http.Client {
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", s.cfg.UpstreamDNS)
	}}
	dialer := &net.Dialer{Resolver: resolver, Timeout: 12 * time.Second}
	return &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		TLSClientConfig:       &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
	}}
}

func randomize(settings Settings) Settings {
	if settings.RandomRadius <= 0 {
		return settings
	}
	// A uniformly distributed point within a circle around the configured location.
	radius := math.Sqrt(randomUnit()) * settings.RandomRadius
	bearing := randomUnit() * 2 * math.Pi
	distance := radius / 6378137
	latitude := settings.Latitude * math.Pi / 180
	longitude := settings.Longitude * math.Pi / 180
	newLatitude := math.Asin(math.Sin(latitude)*math.Cos(distance) + math.Cos(latitude)*math.Sin(distance)*math.Cos(bearing))
	newLongitude := longitude + math.Atan2(math.Sin(bearing)*math.Sin(distance)*math.Cos(latitude), math.Cos(distance)-math.Sin(latitude)*math.Sin(newLatitude))
	settings.Latitude = newLatitude * 180 / math.Pi
	settings.Longitude = math.Mod(newLongitude*180/math.Pi+540, 360) - 180
	return settings
}

func randomUnit() float64 {
	var randomBytes [8]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		return 0.5
	}
	value := uint64(0)
	for _, b := range randomBytes {
		value = value<<8 | uint64(b)
	}
	return float64(value>>11) / (1 << 53)
}

func loadCA(certificatePath, keyPath string) (*x509.Certificate, *rsa.PrivateKey, error) {
	certificatePEM, err := os.ReadFile(certificatePath)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	certificateBlock, _ := pem.Decode(certificatePEM)
	keyBlock, _ := pem.Decode(keyPEM)
	if certificateBlock == nil || keyBlock == nil {
		return nil, nil, errors.New("定位 CA 文件格式无效")
	}
	certificate, err := x509.ParseCertificate(certificateBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, err := x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	return certificate, key, err
}

func createCA() (*x509.Certificate, *rsa.PrivateKey, []byte, []byte, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, nil, nil, err
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Baton Panel Apple Location CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return certificate, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), nil
}

func createLeaf(host string, authority *x509.Certificate, authorityKey *rsa.PrivateKey) (tls.Certificate, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, authority, &key.PublicKey, authorityKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der, authority.Raw}, PrivateKey: key}, nil
}
