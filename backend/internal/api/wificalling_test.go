package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/wificalling"
)

func TestWiFiCallingEventRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	svc, err := wificalling.New(wificalling.Config{ConntrackFile: filepath.Join(dir, "nf_conntrack"), EventFile: filepath.Join(dir, "events.json"), ClientCIDR: "192.168.99.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	NewWiFiCallingHandler(svc).Register(router.Group("/api"))

	request := httptest.NewRequest(http.MethodGet, "/api/wificalling/events", nil)
	writer := httptest.NewRecorder()
	router.ServeHTTP(writer, request)
	if writer.Code != http.StatusOK || writer.Body.String() != "{\"events\":[]}" {
		t.Fatalf("events status = %d body=%s", writer.Code, writer.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/wificalling/events/clear", nil)
	writer = httptest.NewRecorder()
	router.ServeHTTP(writer, request)
	if writer.Code != http.StatusOK || writer.Body.String() != "{\"removed\":0}" {
		t.Fatalf("clear status = %d body=%s", writer.Code, writer.Body.String())
	}
}
