package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/wificalling"
)

type WiFiCallingHandler struct {
	svc *wificalling.Service
}

func NewWiFiCallingHandler(svc *wificalling.Service) *WiFiCallingHandler {
	return &WiFiCallingHandler{svc: svc}
}

func (h *WiFiCallingHandler) Register(rg *gin.RouterGroup) {
	rg.GET("/wificalling", h.Status)
	rg.GET("/wificalling/events", h.Events)
	rg.POST("/wificalling/events/clear", h.ClearEvents)
}

func (h *WiFiCallingHandler) Status(c *gin.Context) {
	status, err := h.svc.Status()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *WiFiCallingHandler) Events(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"events": h.svc.Events()})
}

func (h *WiFiCallingHandler) ClearEvents(c *gin.Context) {
	count, err := h.svc.ClearEvents()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "清空 Wi-Fi Calling 记录失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"removed": count})
}
