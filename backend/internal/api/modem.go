package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/modem"
)

type ModemHandler struct {
	svc *modem.Service
}

func NewModemHandler(svc *modem.Service) *ModemHandler {
	return &ModemHandler{svc: svc}
}

func (h *ModemHandler) Register(rg *gin.RouterGroup) {
	rg.GET("/modem/status", h.Status)
	rg.POST("/modem/connect", h.Connect)
	rg.POST("/modem/disconnect", h.Disconnect)
	rg.POST("/modem/enable", h.Enable)
	rg.POST("/modem/disable", h.Disable)
	rg.GET("/modem/sms", h.ListSMS)
	rg.POST("/modem/sms/init", h.InitSMS)
	rg.POST("/modem/sms/delete", h.DeleteSMS)
	rg.POST("/modem/sms/delete-all", h.DeleteAllSMS)
	rg.GET("/modem/calls", h.ListCalls)
	rg.POST("/modem/calls/clear", h.ClearCallHistory)
}

func (h *ModemHandler) Status(c *gin.Context) {
	m, err := h.svc.Status()
	if err != nil {
		// 没有 modem 也返回 200，前端显示未发现
		c.JSON(http.StatusOK, gin.H{"error": err.Error(), "modem": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"modem": m})
}

func (h *ModemHandler) Connect(c *gin.Context) {
	var req struct {
		APN string `json:"apn"`
	}
	_ = c.ShouldBindJSON(&req)
	if err := h.svc.Connect(req.APN); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *ModemHandler) Disconnect(c *gin.Context) {
	if err := h.svc.Disconnect(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *ModemHandler) Enable(c *gin.Context) {
	if err := h.svc.Enable(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *ModemHandler) Disable(c *gin.Context) {
	if err := h.svc.Disable(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ListSMS GET /api/modem/sms
func (h *ModemHandler) ListSMS(c *gin.Context) {
	list, err := h.svc.ListSMS()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "messages": []any{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": list})
}

// InitSMS POST /api/modem/sms/init —— 通过 AT 命令初始化短信接收（存储切到 ME + CNMI 上报）
func (h *ModemHandler) InitSMS(c *gin.Context) {
	result, err := h.svc.InitSMS()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "result": result})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "result": result})
}

// DeleteSMS POST /api/modem/sms/delete {index: 12}
func (h *ModemHandler) DeleteSMS(c *gin.Context) {
	var req struct {
		ID      string `json:"id"`
		Index   int    `json:"index"`
		Storage string `json:"storage"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if err := h.svc.DeleteSMS(req.ID, req.Index, req.Storage); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// DeleteAllSMS POST /api/modem/sms/delete-all
func (h *ModemHandler) DeleteAllSMS(c *gin.Context) {
	n, err := h.svc.DeleteAllSMS()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "deleted": n})
}

// ListCalls GET /api/modem/calls
func (h *ModemHandler) ListCalls(c *gin.Context) {
	list, err := h.svc.ListCalls()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "calls": []any{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"calls": list})
}

// ClearCallHistory POST /api/modem/calls/clear
func (h *ModemHandler) ClearCallHistory(c *gin.Context) {
	n, err := h.svc.ClearCallHistory()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "cleared": n})
}
