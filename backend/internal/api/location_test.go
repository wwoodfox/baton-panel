package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/location"
)

func TestLocationEventRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	svc, err := location.New(location.Config{
		StateFile:     filepath.Join(dir, "state.json"),
		EventFile:     filepath.Join(dir, "events.json"),
		WiFiInterface: "lo",
	})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	NewLocationHandler(svc).Register(router.Group("/api"))

	request := httptest.NewRequest(http.MethodGet, "/api/location/events", nil)
	writer := httptest.NewRecorder()
	router.ServeHTTP(writer, request)
	if writer.Code != http.StatusOK || writer.Body.String() != "{\"events\":[]}" {
		t.Fatalf("events status = %d body=%s", writer.Code, writer.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/location/events/clear", nil)
	writer = httptest.NewRecorder()
	router.ServeHTTP(writer, request)
	if writer.Code != http.StatusOK || writer.Body.String() != "{\"removed\":0}" {
		t.Fatalf("clear status = %d body=%s", writer.Code, writer.Body.String())
	}
}
