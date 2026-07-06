package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/files"
)

func TestFilesTextMessageRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewFilesHandler(files.New(t.TempDir()))
	h.Register(r.Group("/api"))

	createBody := bytes.NewBufferString(`{"content":"局域网共享文字"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/files/text-messages", createBody)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("create status = %d body=%s, want 200", w.Code, w.Body.String())
	}
	var createResp struct {
		Message files.TextMessage `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if createResp.Message.ID == "" {
		t.Fatal("created message ID is empty")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/files/text-messages", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s, want 200", w.Code, w.Body.String())
	}
	var listResp struct {
		Messages []files.TextMessage `json:"messages"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResp.Messages) != 1 || listResp.Messages[0].Content != "局域网共享文字" {
		t.Fatalf("messages = %+v, want created message", listResp.Messages)
	}

	deleteBody := bytes.NewBufferString(`{"id":"` + createResp.Message.ID + `"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/files/text-messages/remove", deleteBody)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s, want 200", w.Code, w.Body.String())
	}
}
