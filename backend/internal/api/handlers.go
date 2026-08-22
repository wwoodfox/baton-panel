package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Login 处理 POST /api/login
func (h *Handler) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	token, err := h.auth.Login(req.Username, req.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token":       token,
		"username":    req.Username,
		"must_change": h.auth.MustChange(),
	})
}

// ChangePassword 处理 POST /api/password
func (h *Handler) ChangePassword(c *gin.Context) {
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if err := h.auth.ChangePassword(req.OldPassword, req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// Power 处理 POST /api/power {action: "reboot"|"shutdown"}
func (h *Handler) Power(c *gin.Context) {
	var req struct {
		Action string `json:"action"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if req.Action != "reboot" && req.Action != "shutdown" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid action"})
		return
	}
	// 异步执行，避免阻塞 HTTP 响应
	go func() {
		_ = powerAction(h.cfg.Platform.Kind, req.Action)
	}()
	c.JSON(http.StatusOK, gin.H{"ok": true, "action": req.Action})
}
