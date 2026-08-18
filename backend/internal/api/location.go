package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/location"
)

type LocationHandler struct {
	svc *location.Service
}

func NewLocationHandler(svc *location.Service) *LocationHandler {
	return &LocationHandler{svc: svc}
}

func (h *LocationHandler) Register(rg *gin.RouterGroup) {
	rg.GET("/location", h.Status)
	rg.PUT("/location", h.Update)
	rg.POST("/location/toggle", h.Toggle)
	rg.GET("/location/events", h.Events)
	rg.POST("/location/events/clear", h.ClearEvents)
}

func (h *LocationHandler) Events(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"events": h.svc.Events()})
}

func (h *LocationHandler) ClearEvents(c *gin.Context) {
	count, err := h.svc.ClearEvents()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "清空定位记录失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"removed": count})
}

func (h *LocationHandler) RegisterDownload(rg *gin.RouterGroup, wsAuth gin.HandlerFunc) {
	rg.GET("/location/certificate", wsAuth, h.Certificate)
}

func (h *LocationHandler) Status(c *gin.Context) {
	c.JSON(http.StatusOK, h.svc.Status())
}

func (h *LocationHandler) Update(c *gin.Context) {
	var settings location.Settings
	if err := c.ShouldBindJSON(&settings); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "定位参数格式错误"})
		return
	}
	status, err := h.svc.Update(settings)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *LocationHandler) Toggle(c *gin.Context) {
	var request struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&request); err != nil || request.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定定位开关状态"})
		return
	}
	status, err := h.svc.SetEnabled(c.Request.Context(), *request.Enabled)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *LocationHandler) Certificate(c *gin.Context) {
	profile, err := h.svc.CertificateProfile()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Content-Disposition", `attachment; filename="baton-location.mobileconfig"`)
	c.Data(http.StatusOK, "application/x-apple-aspen-config", profile)
}
