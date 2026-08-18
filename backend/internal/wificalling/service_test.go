package wificalling

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStatusClassifiesIKEAndNATTFlows(t *testing.T) {
	dir := t.TempDir()
	conntrack := filepath.Join(dir, "nf_conntrack")
	contents := "ipv4 2 udp 17 30 src=192.168.99.20 dst=203.0.113.20 sport=50000 dport=500 src=203.0.113.20 dst=192.168.99.20 sport=500 dport=50000 mark=0 use=2\n" +
		"ipv4 2 udp 17 30 src=192.168.99.21 dst=203.0.113.21 sport=4500 dport=4500 src=203.0.113.21 dst=192.168.99.21 sport=4500 dport=4500 mark=0 use=2\n" +
		"ipv4 2 udp 17 30 src=192.168.99.23 dst=203.0.113.23 sport=4500 dport=4500 src=203.0.113.23 dst=192.168.99.23 sport=4500 dport=4500 [ASSURED] mark=0 use=2\n" +
		"ipv4 2 udp 17 30 src=192.168.68.23 dst=203.0.113.24 sport=4500 dport=4500 src=203.0.113.24 dst=192.168.68.23 sport=4500 dport=4500 [ASSURED] mark=0 use=2\n"
	if err := os.WriteFile(conntrack, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Config{ConntrackFile: conntrack, EventFile: filepath.Join(dir, "events.json"), ClientCIDR: "192.168.99.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status()
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Devices) != 3 {
		t.Fatalf("devices = %+v, want 3", status.Devices)
	}
	states := map[string]string{}
	for _, device := range status.Devices {
		states[device.IP] = device.State
	}
	if states["192.168.99.20"] != "negotiating" || states["192.168.99.21"] != "nat_t_seen" || states["192.168.99.23"] != "tunnel_active" {
		t.Fatalf("states = %+v", states)
	}
}

func TestEventsPersistStateTransitions(t *testing.T) {
	dir := t.TempDir()
	config := Config{ConntrackFile: filepath.Join(dir, "nf_conntrack"), EventFile: filepath.Join(dir, "events.json"), ClientCIDR: "192.168.99.0/24"}
	svc, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	svc.observe(Status{Devices: []Device{{IP: "192.168.99.23", Endpoint: "198.18.1.67", State: "negotiating"}}})
	svc.observe(Status{Devices: []Device{{IP: "192.168.99.23", Endpoint: "198.18.1.67", State: "tunnel_active", Assured: true}}})
	svc.observe(Status{})

	events := svc.Events()
	if len(events) != 3 || events[0].Kind != "ended" || events[0].Activity != "session_ended" || events[1].State != "tunnel_active" || events[1].Activity != "handshake_succeeded" || events[2].Kind != "observed" {
		t.Fatalf("events = %+v", events)
	}
	restarted, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if events := restarted.Events(); len(events) != 3 {
		t.Fatalf("persisted events = %+v", events)
	}
}

func TestStatusAddsUniqueActiveEPDG(t *testing.T) {
	dir := t.TempDir()
	conntrack := filepath.Join(dir, "nf_conntrack")
	contents := "ipv4 2 udp 17 30 src=192.168.99.23 dst=198.18.1.70 sport=4500 dport=4500 src=198.18.1.70 dst=198.18.0.1 sport=4500 dport=4500 [ASSURED] mark=0 use=2\\n"
	if err := os.WriteFile(conntrack, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/connections" {
			t.Fatalf("path = %s", request.URL.Path)
		}
		_, _ = writer.Write([]byte(`{"connections":[{"metadata":{"network":"udp","host":"epdg.epc.mnc087.mcc234.pub.3gppnetwork.org","destinationIP":"84.246.113.151","destinationPort":"4500"},"upload":1024,"download":2048,"chains":["UK node","proxy"]}]}`))
	}))
	defer server.Close()
	svc, err := New(Config{ConntrackFile: conntrack, EventFile: filepath.Join(dir, "events.json"), ClientCIDR: "192.168.99.0/24", MihomoAPI: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status()
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Devices) != 1 || status.Devices[0].EPDGHost != "epdg.epc.mnc087.mcc234.pub.3gppnetwork.org" || status.Devices[0].EPDGAddress != "84.246.113.151" || status.Devices[0].ProxyNode != "UK node" || status.Devices[0].BytesSent != 1024 || status.Devices[0].BytesReceived != 2048 || !status.Health.MihomoAPIReachable || status.Health.Attribution != "matched" {
		t.Fatalf("devices = %+v", status.Devices)
	}
}
