package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/wifi"
)

type WifiHandler struct {
	svc *wifi.Service
}

func NewWifiHandler(svc *wifi.Service) *WifiHandler {
	return &WifiHandler{svc: svc}
}

func (h *WifiHandler) Register(rg *gin.RouterGroup) {
	rg.GET("/wifi/status", h.Status)
	rg.GET("/wifi/devices", h.Devices)
	rg.POST("/wifi/start", h.Start)
	rg.POST("/wifi/stop", h.Stop)
	rg.POST("/wifi/restart", h.Restart)
	rg.POST("/wifi/devices/:mac/kick", h.KickDevice)
}

func (h *WifiHandler) Status(c *gin.Context) {
	st, err := h.svc.Status()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, st)
}

func (h *WifiHandler) Devices(c *gin.Context) {
	devs, err := h.svc.Devices()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"devices": devs})
}

func (h *WifiHandler) Start(c *gin.Context) {
	var req struct {
		SSID     string `json:"ssid"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		// 允许空 body：复用已有连接启用
	}
	if err := h.svc.Start(req.SSID, req.Password); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *WifiHandler) Stop(c *gin.Context) {
	if err := h.svc.Stop(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *WifiHandler) Restart(c *gin.Context) {
	if err := h.svc.Restart(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *WifiHandler) KickDevice(c *gin.Context) {
	if err := h.svc.KickDevice(c.Param("mac")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
