package proxy

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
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

func TestMihomoCatalogSubscriptionOwnsNodesAndRefreshesAtomically(t *testing.T) {
	service := &fakeCatalogService{}
	content := "vless://11111111-2222-3333-4444-555555555555@one.example.com:443?security=tls&type=ws&host=one.example.com#sub-one\nunsupported://ignored\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(content))
	}))
	defer server.Close()

	catalog, _ := newTestCatalog(t, service)
	catalog.subscriptionsPath = filepath.Join(t.TempDir(), "subscriptions.json")
	catalog.httpClient = server.Client()
	subscription, err := catalog.AddSubscription(context.Background(), "测试订阅", server.URL)
	if err != nil {
		t.Fatalf("AddSubscription returned error: %v", err)
	}
	if subscription.NodeCount != 1 || subscription.IgnoredCount != 1 || subscription.Name != "测试订阅" {
		t.Fatalf("subscription = %+v", subscription)
	}
	nodes, err := catalog.List(context.Background())
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(nodes) != 2 || nodes[1].SubscriptionID != subscription.ID || nodes[1].SubscriptionName != "测试订阅" {
		t.Fatalf("nodes = %+v", nodes)
	}
	if err := catalog.Delete(context.Background(), "sub-one"); err == nil {
		t.Fatal("Delete subscription node returned nil error")
	}

	content = "hysteria2://secret@two.example.com:443#sub-two\n"
	updated, err := catalog.RefreshSubscription(context.Background(), subscription.ID)
	if err != nil {
		t.Fatalf("RefreshSubscription returned error: %v", err)
	}
	if updated.NodeCount != 1 || updated.IgnoredCount != 0 {
		t.Fatalf("updated subscription = %+v", updated)
	}
	nodes, err = catalog.List(context.Background())
	if err != nil {
		t.Fatalf("List after refresh returned error: %v", err)
	}
	if len(nodes) != 2 || nodes[1].Name != "sub-two" || nodes[1].SubscriptionID != subscription.ID {
		t.Fatalf("nodes after refresh = %+v", nodes)
	}
	if err := catalog.DeleteSubscription(context.Background(), subscription.ID); err != nil {
		t.Fatalf("DeleteSubscription returned error: %v", err)
	}
	nodes, err = catalog.List(context.Background())
	if err != nil {
		t.Fatalf("List after delete returned error: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Tag != "hysteria2-uk" {
		t.Fatalf("nodes after delete = %+v", nodes)
	}
}

func TestMihomoCatalogDecodesBase64Subscription(t *testing.T) {
	service := &fakeCatalogService{}
	body := base64.RawStdEncoding.EncodeToString([]byte("vless://uuid@edge.example.com:443?security=tls&type=grpc&serviceName=api#base64-node\n"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	catalog, _ := newTestCatalog(t, service)
	catalog.subscriptionsPath = filepath.Join(t.TempDir(), "subscriptions.json")
	catalog.httpClient = server.Client()
	subscription, err := catalog.AddSubscription(context.Background(), "", server.URL)
	if err != nil {
		t.Fatalf("AddSubscription returned error: %v", err)
	}
	if subscription.NodeCount != 1 || subscription.IgnoredCount != 0 {
		t.Fatalf("subscription = %+v", subscription)
	}
}

func TestMihomoCatalogImportsMihomoYAMLSubscription(t *testing.T) {
	service := &fakeCatalogService{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`
proxies:
  - name: yaml-vless
    type: vless
    server: edge.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
  - name: yaml-ss
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-128-gcm
    password: secret
  - name: provider-direct
    type: direct
`))
	}))
	defer server.Close()

	catalog, _ := newTestCatalog(t, service)
	catalog.subscriptionsPath = filepath.Join(t.TempDir(), "subscriptions.json")
	catalog.httpClient = server.Client()
	subscription, err := catalog.AddSubscription(context.Background(), "", server.URL)
	if err != nil {
		t.Fatalf("AddSubscription returned error: %v", err)
	}
	if subscription.NodeCount != 2 || subscription.IgnoredCount != 1 {
		t.Fatalf("subscription = %+v", subscription)
	}
	nodes, err := catalog.List(context.Background())
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(nodes) != 3 || nodes[1].Name != "yaml-vless" || nodes[2].Name != "yaml-ss" {
		t.Fatalf("nodes = %+v", nodes)
	}
}

func TestMihomoCatalogNamespacesSubscriptionNodeNames(t *testing.T) {
	service := &fakeCatalogService{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`
proxies:
  - name: hysteria2-uk
    type: vless
    server: duplicate.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
  - name: unique-subscription-node
    type: vmess
    server: unique.example.com
    port: 443
    uuid: 22222222-3333-4444-5555-666666666666
    alterId: 0
    cipher: auto
`))
	}))
	defer server.Close()

	catalog, _ := newTestCatalog(t, service)
	catalog.subscriptionsPath = filepath.Join(t.TempDir(), "subscriptions.json")
	catalog.httpClient = server.Client()
	subscription, err := catalog.AddSubscription(context.Background(), "", server.URL)
	if err != nil {
		t.Fatalf("AddSubscription returned error: %v", err)
	}
	if subscription.NodeCount != 2 || subscription.IgnoredCount != 0 {
		t.Fatalf("subscription = %+v", subscription)
	}
	nodes, err := catalog.List(context.Background())
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(nodes) != 3 || nodes[0].Tag != "hysteria2-uk" || nodes[0].SubscriptionID != "" || nodes[1].Name != "hysteria2-uk" || nodes[1].SubscriptionID != subscription.ID || nodes[1].Tag == "hysteria2-uk" || nodes[2].Name != "unique-subscription-node" {
		t.Fatalf("nodes = %+v", nodes)
	}
}

func TestMihomoCatalogRetriesSubscriptionThroughMihomoTunnel(t *testing.T) {
	service := &fakeCatalogService{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hysteria2://secret@tunnel.example.com:443#tunnel-node\n"))
	}))
	defer server.Close()

	catalog, _ := newTestCatalog(t, service)
	catalog.subscriptionsPath = filepath.Join(t.TempDir(), "subscriptions.json")
	catalog.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("direct route timed out")
	})}
	catalog.localProxyClient = nil
	catalog.tunnelHTTPClient = server.Client()
	catalog.tunnelAvailable = func() bool { return true }

	subscription, err := catalog.AddSubscription(context.Background(), "", server.URL)
	if err != nil {
		t.Fatalf("AddSubscription returned error: %v", err)
	}
	if subscription.NodeCount != 1 || subscription.Name != "127.0.0.1" {
		t.Fatalf("subscription = %+v", subscription)
	}
}

func TestMihomoCatalogUsesLocalMihomoProxyForSubscription(t *testing.T) {
	service := &fakeCatalogService{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hysteria2://secret@local-proxy.example.com:443#local-proxy-node\n"))
	}))
	defer server.Close()

	catalog, _ := newTestCatalog(t, service)
	catalog.subscriptionsPath = filepath.Join(t.TempDir(), "subscriptions.json")
	catalog.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("direct route timed out")
	})}
	catalog.localProxyClient = server.Client()
	catalog.tunnelHTTPClient = nil

	subscription, err := catalog.AddSubscription(context.Background(), "", server.URL)
	if err != nil {
		t.Fatalf("AddSubscription returned error: %v", err)
	}
	if subscription.NodeCount != 1 || subscription.Name != "127.0.0.1" {
		t.Fatalf("subscription = %+v", subscription)
	}
}

func TestSubscriptionRequestFailureDoesNotExposeSubscriptionURL(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://example.com/private-token", Err: errors.New("connection refused")}
	if got := subscriptionRequestFailure(err); got != "网络连接失败" {
		t.Fatalf("subscriptionRequestFailure = %q", got)
	}
}

func TestSubscriptionTransportUsesHTTP1(t *testing.T) {
	transport := newSubscriptionTransport()
	if transport.ForceAttemptHTTP2 {
		t.Fatal("ForceAttemptHTTP2 = true, want false")
	}
	if transport.TLSNextProto == nil || len(transport.TLSNextProto) != 0 {
		t.Fatalf("TLSNextProto = %#v, want empty map", transport.TLSNextProto)
	}
	if transport.TLSClientConfig == nil || len(transport.TLSClientConfig.NextProtos) != 1 || transport.TLSClientConfig.NextProtos[0] != "http/1.1" {
		t.Fatalf("TLSClientConfig.NextProtos = %#v, want [http/1.1]", transport.TLSClientConfig)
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
	if _, _, err := parseNodeURI("vless://example"); err == nil {
		t.Fatal("invalid VLESS URI returned nil error")
	}
}

func TestParseShadowsocksURIWithUDP(t *testing.T) {
	credentials := base64.RawURLEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:secret-value"))
	entry, node, err := parseNodeURI("ss://" + credentials + "@sg.example.com:8388?udp=1#Singapore%20SS")
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "Singapore SS" || node.Type != "Shadowsocks" || entry["type"] != "ss" || entry["cipher"] != "chacha20-ietf-poly1305" || entry["password"] != "secret-value" || entry["server"] != "sg.example.com" || entry["port"] != 8388 || entry["udp"] != true {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
}

func TestParseLegacyShadowsocksURI(t *testing.T) {
	payload := base64.RawStdEncoding.EncodeToString([]byte("aes-256-gcm:secret@uk.example.com:443"))
	entry, node, err := parseNodeURI("ss://" + payload + "#legacy-ss")
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "legacy-ss" || node.Type != "Shadowsocks" || entry["cipher"] != "aes-256-gcm" || entry["password"] != "secret" || entry["server"] != "uk.example.com" || entry["port"] != 443 || entry["udp"] != true {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
}

func TestParseVLESSRealityTCPURI(t *testing.T) {
	raw := "vless://11111111-2222-3333-4444-555555555555@uk.example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=public-key-value&sid=abcd&type=tcp&udp=1#UK%20Reality"
	entry, node, err := parseNodeURI(raw)
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "UK Reality" || node.Type != "VLESS" || entry["type"] != "vless" || entry["network"] != "tcp" || entry["tls"] != true || entry["encryption"] != "" || entry["udp"] != true {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
	if entry["flow"] != "xtls-rprx-vision" || entry["servername"] != "www.microsoft.com" || entry["client-fingerprint"] != "chrome" {
		t.Fatalf("entry=%#v", entry)
	}
	reality, ok := entry["reality-opts"].(map[string]any)
	if !ok || reality["public-key"] != "public-key-value" || reality["short-id"] != "abcd" {
		t.Fatalf("reality options=%#v", entry["reality-opts"])
	}
}

func TestParseLegacyVLESSWebSocketURI(t *testing.T) {
	raw := `vless\://OjNjMTVjYzgyLWE5YTctNDkyZC1iMjRkLWY0NzNiZjA4YTIzYUB3cy1zZy5mZW5sZW5zLmNvbTo0NDM?path=/ab-XWN91GP1L-JFTi2G3VoLD&remarks=oracle-sg-VLESS-WS-CF&obfsParam=ws-sg.fenlens.com&obfs=websocket&tls=1&peer=ws-sg.fenlens.com&alpn=http/1.1&udp=1`
	entry, node, err := parseNodeURI(raw)
	if err != nil {
		t.Fatalf("parseNodeURI returned error: %v", err)
	}
	if node.Tag != "oracle-sg-VLESS-WS-CF" || node.Type != "VLESS" || entry["server"] != "ws-sg.fenlens.com" || entry["port"] != 443 || entry["uuid"] != "3c15cc82-a9a7-492d-b24d-f473bf08a23a" || entry["network"] != "ws" || entry["tls"] != true || entry["servername"] != "ws-sg.fenlens.com" {
		t.Fatalf("node=%+v entry=%#v", node, entry)
	}
	options, ok := entry["ws-opts"].(map[string]any)
	if !ok || options["path"] != "/ab-XWN91GP1L-JFTi2G3VoLD" || options["headers"].(map[string]string)["Host"] != "ws-sg.fenlens.com" {
		t.Fatalf("ws options=%#v", entry["ws-opts"])
	}
}

func TestParseVLESSTransports(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		options string
	}{
		{"websocket", "vless://uuid@edge.example.com:443?security=tls&type=ws&host=cdn.example.com&path=%2Fws#ws", "ws-opts"},
		{"grpc", "vless://uuid@edge.example.com:443?security=tls&type=grpc&serviceName=grpc-service#grpc", "grpc-opts"},
		{"http2", "vless://uuid@edge.example.com:443?security=tls&type=h2&host=cdn.example.com&path=%2Fconnect#h2", "h2-opts"},
		{"xhttp", "vless://uuid@edge.example.com:443?security=tls&type=xhttp&host=cdn.example.com&path=%2Fconnect&mode=stream-one#xhttp", "xhttp-opts"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entry, node, err := parseNodeURI(test.raw)
			if err != nil {
				t.Fatalf("parseNodeURI returned error: %v", err)
			}
			if node.Type != "VLESS" || entry["type"] != "vless" || entry["network"] == "tcp" || entry[test.options] == nil {
				t.Fatalf("node=%+v entry=%#v", node, entry)
			}
		})
	}
}

func TestParseVLESSRejectsIncompleteReality(t *testing.T) {
	if _, _, err := parseNodeURI("vless://uuid@edge.example.com:443?security=reality&type=tcp"); err == nil {
		t.Fatal("Reality link without public key returned nil error")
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
