package proxy

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type fakeCatalogService struct {
	active      bool
	restarts    int
	restartErr  error
	activeError error
}

func (s *fakeCatalogService) Active(context.Context, string) (bool, error) {
	return s.active, s.activeError
}

func (s *fakeCatalogService) Restart(context.Context, string) error {
	s.restarts++
	return s.restartErr
}

const catalogConfig = `
proxies:
  - name: hysteria2-uk
    type: hysteria2
    server: eu.example.com
    port: 443
    password: old-password
proxy-groups:
  - name: proxy
    type: select
    proxies:
      - hysteria2-uk
  - name: fallback
    type: select
    proxies:
      - hysteria2-uk
rules:
  - MATCH,proxy
`

func newTestCatalog(t *testing.T, service *fakeCatalogService) (*MihomoCatalog, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(catalogConfig), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return NewMihomoCatalog(path, "proxy", "mihomo", WithCatalogService(service)), path
}

func TestMihomoCatalogAddsNodeAndRestartsActiveService(t *testing.T) {
	service := &fakeCatalogService{active: true}
	catalog, path := newTestCatalog(t, service)

	node, err := catalog.Add(context.Background(), "hysteria2://secret@example.com:443?peer=edge.example.com&insecure=1&mport=443-8443#new-hy2")
	if err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	if node.Tag != "new-hy2" || node.Type != "Hysteria2" {
		t.Fatalf("node = %+v", node)
	}
	if service.restarts != 1 {
		t.Fatalf("restarts = %d, want 1", service.restarts)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	proxies, err := proxyEntries(config)
	if err != nil {
		t.Fatalf("proxyEntries: %v", err)
	}
	if len(proxies) != 2 || stringValue(proxies[1]["name"]) != "new-hy2" || stringValue(proxies[1]["ports"]) != "443-8443" {
		t.Fatalf("proxies = %#v", proxies)
	}
	if value, ok := proxies[1]["skip-cert-verify"].(bool); !ok || !value {
		t.Fatalf("skip-cert-verify = %#v", proxies[1]["skip-cert-verify"])
	}

	nodes, err := catalog.List(context.Background())
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(nodes) != 2 || nodes[1].Tag != "new-hy2" {
		t.Fatalf("nodes = %+v", nodes)
	}
}

func TestMihomoCatalogDeletesNodeFromAllGroupsWithoutRestartWhenStopped(t *testing.T) {
	service := &fakeCatalogService{}
	catalog, path := newTestCatalog(t, service)
	if err := catalog.Delete(context.Background(), "hysteria2-uk"); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
	if service.restarts != 0 {
		t.Fatalf("restarts = %d, want 0", service.restarts)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if strings.Contains(string(data), "hysteria2-uk") {
		t.Fatalf("deleted node remains in config: %s", data)
	}
}

func TestMihomoCatalogRestoresConfigWhenRestartFails(t *testing.T) {
	service := &fakeCatalogService{active: true, restartErr: errors.New("bad config")}
	catalog, path := newTestCatalog(t, service)

	if _, err := catalog.Add(context.Background(), "anytls://secret@example.com:443?fingerprint=chrome#new-anytls"); err == nil {
		t.Fatal("Add returned nil error")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if string(data) != catalogConfig {
		t.Fatalf("config was not restored: %s", data)
	}
	if service.restarts != 2 {
		t.Fatalf("restarts = %d, want 2", service.restarts)
	}
}

func TestMihomoCatalogAddsDirectClientBeforeOtherRules(t *testing.T) {
	service := &fakeCatalogService{active: true}
	catalog, path := newTestCatalog(t, service)

	client, err := catalog.AddDirectClient(context.Background(), "192.168.99.225")
	if err != nil {
		t.Fatalf("AddDirectClient returned error: %v", err)
	}
	if client.IP != "192.168.99.225" {
		t.Fatalf("client = %+v", client)
	}
	if service.restarts != 1 {
		t.Fatalf("restarts = %d, want 1", service.restarts)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	rules, err := configRules(config)
	if err != nil {
		t.Fatalf("configRules: %v", err)
	}
	if len(rules) != 2 || rules[0] != "SRC-IP-CIDR,192.168.99.225/32,DIRECT" || rules[1] != "MATCH,proxy" {
		t.Fatalf("rules = %#v", rules)
	}

	clients, err := catalog.ListDirectClients(context.Background())
	if err != nil {
		t.Fatalf("ListDirectClients returned error: %v", err)
	}
	if len(clients) != 1 || clients[0].IP != "192.168.99.225" {
		t.Fatalf("clients = %+v", clients)
	}
	if _, err := catalog.AddDirectClient(context.Background(), "192.168.99.225"); err == nil {
		t.Fatal("duplicate AddDirectClient returned nil error")
	}
}

func TestMihomoCatalogDeletesDirectClientWithoutRestartWhenStopped(t *testing.T) {
	service := &fakeCatalogService{}
	catalog, _ := newTestCatalog(t, service)
	if _, err := catalog.AddDirectClient(context.Background(), "192.168.99.225"); err != nil {
		t.Fatalf("AddDirectClient returned error: %v", err)
	}
	if err := catalog.DeleteDirectClient(context.Background(), "192.168.99.225"); err != nil {
		t.Fatalf("DeleteDirectClient returned error: %v", err)
	}
	if service.restarts != 0 {
		t.Fatalf("restarts = %d, want 0", service.restarts)
	}
	clients, err := catalog.ListDirectClients(context.Background())
	if err != nil {
		t.Fatalf("ListDirectClients returned error: %v", err)
	}
	if len(clients) != 0 {
		t.Fatalf("clients = %+v, want none", clients)
	}
	if _, err := catalog.AddDirectClient(context.Background(), "2001:db8::1"); err == nil {
		t.Fatal("IPv6 AddDirectClient returned nil error")
	}
}

func TestParseNodeURI(t *testing.T) {
	entry, node, err := parseNodeURI("anytls://secret@example.com:443?peer=edge.example.com&insecure=1&udp=1&fingerprint=chrome#anytls-test")
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "anytls-test" || node.Type != "AnyTLS" {
		t.Fatalf("node = %+v", node)
	}
	if stringValue(entry["client-fingerprint"]) != "chrome" || stringValue(entry["sni"]) != "edge.example.com" {
		t.Fatalf("entry = %#v", entry)
	}
	if _, _, err := parseNodeURI("trojan://secret@example.com:443"); err == nil {
		t.Fatal("unsupported URI returned nil error")
	}
}

func TestParseVMessHTTPURIWithUDP(t *testing.T) {
	entry, node, err := parseNodeURI("vmess://11111111-2222-3333-4444-555555555555@uk.example.com:443?alterId=0&encryption=auto&security=tls&type=http&host=edge.example.com&path=%2Fconnect&alpn=h2,http%2F1.1&fp=chrome&packetEncoding=packetaddr#UK%20VMess")
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "UK VMess" || node.Type != "VMess HTTP" || stringValue(entry["type"]) != "vmess" || entry["udp"] != true || entry["packet-encoding"] != "packetaddr" {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
	options, ok := entry["http-opts"].(map[string]any)
	if !ok || options["method"] != "GET" || options["path"].([]string)[0] != "/connect" {
		t.Fatalf("http options = %#v", entry["http-opts"])
	}
}

func TestParseSubscriptionVMessHTTPURIWithEncodedCredentials(t *testing.T) {
	raw := "vmess://YXV0bzpjY2EwMDJlNS1hYzdhLTQwY2EtYjlkNi1hZDA5MTkzYzMzMjRAemJjeGJuZi1mZ2Rzcy5ld2Zld2ZzLmNsaWNrOjEwNTAx?path=/3ca0c6e5-53b2-498d-8109-b8a44e53d7b6&remarks=%E8%BE%BD%E5%BE%B7%E9%9A%A7%E9%81%93-%E8%8B%B1%E5%9B%BD%205x&obfsParam=tms.dingtalk.com&obfs=http&tfo=1&udp=1&alterId=0"
	entry, node, err := parseNodeURI(raw)
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "辽德隧道-英国 5x" || entry["uuid"] != "cca002e5-ac7a-40ca-b9d6-ad09193c3324" || entry["cipher"] != "auto" || entry["udp"] != true {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
	options := entry["http-opts"].(map[string]any)
	if options["path"].([]string)[0] != "/3ca0c6e5-53b2-498d-8109-b8a44e53d7b6" || options["headers"].(map[string][]string)["Host"][0] != "tms.dingtalk.com" {
		t.Fatalf("http options = %#v", options)
	}
}

func TestParseLegacyVMessHTTPURIWithUDP(t *testing.T) {
	payload := `{"v":"2","ps":"legacy-uk","add":"uk.example.com","port":"443","id":"11111111-2222-3333-4444-555555555555","aid":"0","scy":"auto","net":"http","host":"edge.example.com","path":"/connect","tls":"tls","sni":"edge.example.com","allowInsecure":"0"}`
	entry, node, err := parseNodeURI("vmess://" + base64.StdEncoding.EncodeToString([]byte(payload)))
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "legacy-uk" || node.Type != "VMess HTTP" || entry["udp"] != true || entry["tls"] != true || entry["servername"] != "edge.example.com" {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
}

func TestParseSubscriptionVLESSWebSocketURI(t *testing.T) {
	authority := base64.StdEncoding.EncodeToString([]byte(":11111111-2222-3333-4444-555555555555@ws.example.com:443"))
	raw := "vless://" + authority + "?path=%2Fconnect&remarks=example-vless-ws&obfsParam=edge.example.com&obfs=websocket&tls=1&peer=edge.example.com&alpn=http%2F1.1&udp=1"
	entry, node, err := parseNodeURI(raw)
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "example-vless-ws" || node.Type != "VLESS" || entry["type"] != "vless" || entry["uuid"] != "11111111-2222-3333-4444-555555555555" || entry["udp"] != true || entry["tls"] != true || entry["servername"] != "edge.example.com" {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
	wsOptions, ok := entry["ws-opts"].(map[string]any)
	if !ok || wsOptions["path"] != "/connect" {
		t.Fatalf("ws options = %#v", entry["ws-opts"])
	}
	headers, ok := wsOptions["headers"].(map[string]string)
	if !ok || headers["Host"] != "edge.example.com" {
		t.Fatalf("ws headers = %#v", wsOptions["headers"])
	}
	alpn, ok := entry["alpn"].([]string)
	if !ok || len(alpn) != 1 || alpn[0] != "http/1.1" {
		t.Fatalf("alpn = %#v", entry["alpn"])
	}
}

func TestParseVLESSRejectsNonWebSocketTransport(t *testing.T) {
	if _, _, err := parseNodeURI("vless://11111111-2222-3333-4444-555555555555@example.com:443?type=grpc"); err == nil {
		t.Fatal("unsupported VLESS transport returned nil error")
	}
}
