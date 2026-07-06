package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/interfaces"
)

func TestInterfacesRouteReturnsSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewInterfacesHandler(interfaces.NewService(
		interfaces.WithNetRoot(t.TempDir()),
		interfaces.WithUSBRoot(t.TempDir()),
		interfaces.WithRunner(func(name string, args ...string) ([]byte, error) {
			return []byte("[]"), nil
		}),
	))
	h.Register(r.Group("/api"))

	req := httptest.NewRequest(http.MethodGet, "/api/interfaces", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200", w.Code, w.Body.String())
	}
	var resp interfaces.Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Network == nil || resp.USB == nil {
		t.Fatalf("snapshot = %+v, want non-nil network and usb slices", resp)
	}
}
