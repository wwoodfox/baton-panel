package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/proxy"
)

type fakeProxyController struct {
	status proxy.Status
	err    error
	last   string
}

type fakeProxyCatalog struct {
	nodes         []proxy.Node
	addedURI      string
	deleted       string
	directClients []proxy.DirectClient
	subscriptions []proxy.Subscription
	err           error
}

func (f *fakeProxyCatalog) List(context.Context) ([]proxy.Node, error) {
	return f.nodes, f.err
}

func (f *fakeProxyCatalog) Add(_ context.Context, uri string) (proxy.Node, error) {
	if f.err != nil {
		return proxy.Node{}, f.err
	}
	f.addedURI = uri
	node := proxy.Node{Tag: "new-anytls", Type: "AnyTLS"}
	f.nodes = append(f.nodes, node)
	return node, nil
}

func (f *fakeProxyCatalog) Delete(_ context.Context, tag string) error {
	if f.err != nil {
		return f.err
	}
	f.deleted = tag
	return nil
}

func (f *fakeProxyCatalog) ListSubscriptions(context.Context) ([]proxy.Subscription, error) {
	return f.subscriptions, f.err
}

func (f *fakeProxyCatalog) AddSubscription(_ context.Context, name, url string) (proxy.Subscription, error) {
	if f.err != nil {
		return proxy.Subscription{}, f.err
	}
	subscription := proxy.Subscription{ID: "sub-1", Name: name, URL: url, NodeCount: 2}
	f.subscriptions = append(f.subscriptions, subscription)
	return subscription, nil
}

func (f *fakeProxyCatalog) RefreshSubscription(_ context.Context, id string) (proxy.Subscription, error) {
	if f.err != nil {
		return proxy.Subscription{}, f.err
	}
	for _, subscription := range f.subscriptions {
		if subscription.ID == id {
			return subscription, nil
		}
	}
	return proxy.Subscription{}, errors.New("not found")
}

func (f *fakeProxyCatalog) DeleteSubscription(_ context.Context, id string) error {
	if f.err != nil {
		return f.err
	}
	for index, subscription := range f.subscriptions {
		if subscription.ID == id {
			f.subscriptions = append(f.subscriptions[:index], f.subscriptions[index+1:]...)
			return nil
		}
	}
	return errors.New("not found")
}

func (f *fakeProxyCatalog) ListDirectClients(context.Context) ([]proxy.DirectClient, error) {
	return f.directClients, f.err
}

func (f *fakeProxyCatalog) AddDirectClient(_ context.Context, ip string) (proxy.DirectClient, error) {
	if f.err != nil {
		return proxy.DirectClient{}, f.err
	}
	client := proxy.DirectClient{IP: ip}
	f.directClients = append(f.directClients, client)
	return client, nil
}

func (f *fakeProxyCatalog) DeleteDirectClient(_ context.Context, ip string) error {
	if f.err != nil {
		return f.err
	}
	for index, client := range f.directClients {
		if client.IP == ip {
			f.directClients = append(f.directClients[:index], f.directClients[index+1:]...)
			return nil
		}
	}
	return errors.New("not found")
}

func (f *fakeProxyController) Status(context.Context) (proxy.Status, error) {
	return f.status, f.err
}

func (f *fakeProxyController) Select(_ context.Context, tag string) (proxy.Status, error) {
	if f.err != nil {
		return proxy.Status{}, f.err
	}
	for i := range f.status.Nodes {
		f.status.Nodes[i].Selected = f.status.Nodes[i].Tag == tag
		if f.status.Nodes[i].Selected {
			f.status.Selected = tag
			f.status.Enabled = tag != "direct"
			if f.status.Enabled {
				f.last = tag
			}
			return f.status, nil
		}
	}
	return proxy.Status{}, errors.New("unknown node")
}

func (f *fakeProxyController) SetEnabled(ctx context.Context, enabled bool) (proxy.Status, error) {
	if !enabled {
		return f.Select(ctx, "direct")
	}
	if f.last != "" {
		return f.Select(ctx, f.last)
	}
	return f.Select(ctx, "hysteria2-uk")
}

func TestProxyRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	controller := &fakeProxyController{status: proxy.Status{
		Selector: "proxy",
		Selected: "hysteria2-uk",
		Enabled:  true,
		Nodes: []proxy.Node{
			{Tag: "hysteria2-uk", Type: "Hysteria2", Selected: true},
			{Tag: "anytls-uk", Type: "AnyTLS"},
			{Tag: "direct", Type: "Direct"},
		},
	}}
	r := gin.New()
	NewProxyHandler(controller).Register(r.Group("/api"))

	req := httptest.NewRequest(http.MethodGet, "/api/proxy/status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/proxy/select", bytes.NewBufferString(`{"node":"anytls-uk"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("select status = %d body=%s, want 200", w.Code, w.Body.String())
	}
	var response proxy.Status
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Selected != "anytls-uk" {
		t.Fatalf("selected = %q", response.Selected)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/proxy/toggle", bytes.NewBufferString(`{"enabled":false}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("toggle status = %d body=%s, want 200", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode toggle response: %v", err)
	}
	if response.Enabled || response.Selected != "direct" {
		t.Fatalf("disabled status = %+v", response)
	}
}

func TestProxyNodeRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	controller := &fakeProxyController{status: proxy.Status{
		Selector: "proxy",
		Selected: "hysteria2-uk",
		Enabled:  true,
		Nodes: []proxy.Node{
			{Tag: "hysteria2-uk", Type: "Hysteria2", Selected: true},
			{Tag: "anytls-uk", Type: "AnyTLS"},
		},
	}}
	catalog := &fakeProxyCatalog{nodes: []proxy.Node{{Tag: "hysteria2-uk", Type: "Hysteria2"}, {Tag: "anytls-uk", Type: "AnyTLS"}}}
	r := gin.New()
	NewProxyHandler(controller, catalog).Register(r.Group("/api"))

	req := httptest.NewRequest(http.MethodGet, "/api/proxy/nodes", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("anytls-uk")) {
		t.Fatalf("list status = %d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/proxy/nodes", bytes.NewBufferString(`{"uri":"anytls://secret@example.com:443#new-anytls"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated || catalog.addedURI == "" {
		t.Fatalf("add status = %d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/proxy/nodes/anytls-uk", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent || catalog.deleted != "anytls-uk" {
		t.Fatalf("delete status = %d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/proxy/nodes/hysteria2-uk", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("active delete status = %d body=%s", w.Code, w.Body.String())
	}
}

func TestProxySubscriptionRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	controller := &fakeProxyController{}
	catalog := &fakeProxyCatalog{}
	r := gin.New()
	NewProxyHandler(controller, catalog).Register(r.Group("/api"))

	req := httptest.NewRequest(http.MethodPost, "/api/proxy/subscriptions", bytes.NewBufferString(`{"name":"英国订阅","url":"https://example.com/sub"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated || len(catalog.subscriptions) != 1 {
		t.Fatalf("add status=%d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/proxy/subscriptions/sub-1/refresh", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("英国订阅")) {
		t.Fatalf("refresh status=%d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/proxy/subscriptions/sub-1", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent || len(catalog.subscriptions) != 0 {
		t.Fatalf("delete status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestProxyDirectClientRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	controller := &fakeProxyController{}
	catalog := &fakeProxyCatalog{directClients: []proxy.DirectClient{{IP: "192.168.99.226"}}}
	r := gin.New()
	NewProxyHandler(controller, catalog).Register(r.Group("/api"))

	req := httptest.NewRequest(http.MethodGet, "/api/proxy/direct-clients", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("192.168.99.226")) {
		t.Fatalf("list status = %d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/proxy/direct-clients", bytes.NewBufferString(`{"ip":"192.168.99.225"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated || len(catalog.directClients) != 2 {
		t.Fatalf("add status = %d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/proxy/direct-clients/192.168.99.225", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent || len(catalog.directClients) != 1 {
		t.Fatalf("delete status = %d body=%s", w.Code, w.Body.String())
	}
}
