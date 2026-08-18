package proxy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeSystemService struct {
	active bool
	calls  []bool
}

func (s *fakeSystemService) Active(context.Context, string) (bool, error) {
	return s.active, nil
}

func (s *fakeSystemService) SetEnabled(_ context.Context, _ string, enabled bool) error {
	s.active = enabled
	s.calls = append(s.calls, enabled)
	return nil
}

func TestStatusReturnsSelectorNodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/proxies" {
			t.Fatalf("path = %s, want /proxies", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
			"proxy":        map[string]any{"type": "Selector", "all": []string{"hysteria2-uk", "anytls-uk", "direct"}, "now": "hysteria2-uk"},
			"hysteria2-uk": map[string]any{"type": "Hysteria2"},
			"anytls-uk":    map[string]any{"type": "AnyTLS"},
			"direct":       map[string]any{"type": "Direct"},
		}})
	}))
	defer server.Close()

	status, err := New(server.URL, "proxy", "direct", "secret").Status(context.Background())
	if err != nil {
		t.Fatalf("Status returned error: %v", err)
	}
	if status.Selected != "hysteria2-uk" || !status.Enabled || len(status.Nodes) != 3 {
		t.Fatalf("status = %+v", status)
	}
	if !status.Nodes[0].Selected || status.Nodes[0].Type != "Hysteria2" {
		t.Fatalf("first node = %+v", status.Nodes[0])
	}
}

func TestSelectChangesAllowedNode(t *testing.T) {
	selected := "hysteria2-uk"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case http.MethodGet + " /proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
				"proxy":        map[string]any{"type": "Selector", "all": []string{"hysteria2-uk", "anytls-uk", "direct"}, "now": selected},
				"hysteria2-uk": map[string]any{"type": "Hysteria2"},
				"anytls-uk":    map[string]any{"type": "AnyTLS"},
				"direct":       map[string]any{"type": "Direct"},
			}})
		case http.MethodPut + " /proxies/proxy":
			var request struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			selected = request.Name
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	status, err := New(server.URL, "proxy", "direct", "").Select(context.Background(), "anytls-uk")
	if err != nil {
		t.Fatalf("Select returned error: %v", err)
	}
	if status.Selected != "anytls-uk" || !status.Nodes[1].Selected {
		t.Fatalf("status = %+v", status)
	}
}

func TestSelectRejectsUnknownNode(t *testing.T) {
	putCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			putCalled = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
			"proxy":        map[string]any{"type": "Selector", "all": []string{"hysteria2-uk", "direct"}, "now": "hysteria2-uk"},
			"hysteria2-uk": map[string]any{"type": "Hysteria2"},
			"direct":       map[string]any{"type": "Direct"},
		}})
	}))
	defer server.Close()

	if _, err := New(server.URL, "proxy", "direct", "").Select(context.Background(), "unknown"); err == nil {
		t.Fatal("Select returned nil error")
	}
	if putCalled {
		t.Fatal("PUT called for unknown node")
	}
}

func TestSetEnabledRestoresLastProxyNode(t *testing.T) {
	selected := "anytls-uk"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case http.MethodGet + " /proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
				"proxy":        map[string]any{"type": "Selector", "all": []string{"hysteria2-uk", "anytls-uk", "direct"}, "now": selected},
				"hysteria2-uk": map[string]any{"type": "Hysteria2"},
				"anytls-uk":    map[string]any{"type": "AnyTLS"},
				"direct":       map[string]any{"type": "Direct"},
			}})
		case http.MethodPut + " /proxies/proxy":
			var request struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			selected = request.Name
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	svc := New(server.URL, "proxy", "direct", "")
	status, err := svc.SetEnabled(context.Background(), false)
	if err != nil {
		t.Fatalf("SetEnabled(false) returned error: %v", err)
	}
	if status.Enabled || status.Selected != "direct" {
		t.Fatalf("disabled status = %+v", status)
	}

	status, err = svc.SetEnabled(context.Background(), true)
	if err != nil {
		t.Fatalf("SetEnabled(true) returned error: %v", err)
	}
	if !status.Enabled || status.Selected != "anytls-uk" {
		t.Fatalf("enabled status = %+v", status)
	}
}

func TestManagedServiceToggleStopsDaemonInsteadOfSelectingDirect(t *testing.T) {
	manager := &fakeSystemService{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/proxies" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
			"proxy":        map[string]any{"type": "Selector", "all": []string{"hysteria2-uk", "anytls-uk"}, "now": "hysteria2-uk"},
			"hysteria2-uk": map[string]any{"type": "Hysteria2"},
			"anytls-uk":    map[string]any{"type": "AnyTLS"},
		}})
	}))
	defer server.Close()

	svc := New(server.URL, "proxy", "direct", "", WithServiceManager("mihomo", manager))
	status, err := svc.Status(context.Background())
	if err != nil {
		t.Fatalf("Status returned error: %v", err)
	}
	if status.Enabled || status.Nodes == nil || len(status.Nodes) != 0 {
		t.Fatalf("inactive managed status = %+v", status)
	}

	status, err = svc.SetEnabled(context.Background(), true)
	if err != nil {
		t.Fatalf("SetEnabled(true) returned error: %v", err)
	}
	if !status.Enabled || status.Selected != "hysteria2-uk" {
		t.Fatalf("enabled managed status = %+v", status)
	}

	status, err = svc.SetEnabled(context.Background(), false)
	if err != nil {
		t.Fatalf("SetEnabled(false) returned error: %v", err)
	}
	if status.Enabled || len(manager.calls) != 2 || manager.calls[0] != true || manager.calls[1] != false {
		t.Fatalf("disabled managed status = %+v calls=%v", status, manager.calls)
	}
}
