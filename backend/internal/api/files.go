package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/files"
)

type FilesHandler struct {
	svc *files.Service
}

func NewFilesHandler(svc *files.Service) *FilesHandler {
	return &FilesHandler{svc: svc}
}

// Register 注册文件管理路由（除 download 外）。
// 挂在已带 AuthMiddleware 的 authed 组上，用于 ajax 请求（带 Authorization header）。
func (h *FilesHandler) Register(authed *gin.RouterGroup) {
	authed.GET("/files", h.List)
	authed.POST("/files/upload", h.Upload)
	authed.POST("/files/mkdir", h.Mkdir)
	authed.POST("/files/rename", h.Rename)
	authed.POST("/files/remove", h.Remove)
	authed.GET("/files/usage", h.Usage)
	authed.GET("/files/text-messages", h.ListTextMessages)
	authed.POST("/files/text-messages", h.CreateTextMessage)
	authed.POST("/files/text-messages/remove", h.RemoveTextMessage)
}

// RegisterDownload 把下载路由挂到不带 AuthMiddleware 的组上，用 wsAuth 鉴权
// （浏览器 <a download> 直接发请求，无法带 Authorization header，靠 query token）。
func (h *FilesHandler) RegisterDownload(rg *gin.RouterGroup, wsAuth gin.HandlerFunc) {
	rg.GET("/files/download", wsAuth, h.Download)
}

// List GET /api/files?path=/sub/dir
func (h *FilesHandler) List(c *gin.Context) {
	path := c.Query("path")
	entries, err := h.svc.List(path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries})
}

// Download GET /api/files/download?path=/foo/bar.txt
func (h *FilesHandler) Download(c *gin.Context) {
	path := c.Query("path")
	f, err := h.svc.Open(path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	defer f.Close()
	c.Header("Content-Disposition", `attachment; filename="`+filepath.Base(path)+`"`)
	c.Status(http.StatusOK)
	io.Copy(c.Writer, f)
}

// Upload POST /api/files/upload
// multipart: field "file" + form field "path" (目标目录)
func (h *FilesHandler) Upload(c *gin.Context) {
	targetDir := c.PostForm("path")
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "未收到文件: " + err.Error()})
		return
	}
	dst, err := h.svc.UploadPath(targetDir, file.Filename)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := c.SaveUploadedFile(file, dst); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "path": filepath.Join(targetDir, file.Filename)})
}

// Mkdir POST /api/files/mkdir {path: "/new/dir"}
func (h *FilesHandler) Mkdir(c *gin.Context) {
	var req struct {
		Path string `json:"path"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if err := h.svc.Mkdir(req.Path); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// Rename POST /api/files/rename {old:"/a.txt", new:"/b.txt"}
func (h *FilesHandler) Rename(c *gin.Context) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if err := h.svc.Rename(req.Old, req.New); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// Remove POST /api/files/remove {path:"/foo"}
func (h *FilesHandler) Remove(c *gin.Context) {
	var req struct {
		Path string `json:"path"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if err := h.svc.Remove(req.Path); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// Usage GET /api/files/usage
func (h *FilesHandler) Usage(c *gin.Context) {
	total, used, err := h.svc.DiskUsage()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"total":       total,
		"used":        used,
		"free":        total - used,
		"usedPercent": percent(used, total),
	})
}

// ListTextMessages GET /api/files/text-messages
func (h *FilesHandler) ListTextMessages(c *gin.Context) {
	messages, err := h.svc.ListTextMessages()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": messages})
}

// CreateTextMessage POST /api/files/text-messages {content:"..."}
func (h *FilesHandler) CreateTextMessage(c *gin.Context) {
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	msg, err := h.svc.CreateTextMessage(req.Content)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "message": msg})
}

// RemoveTextMessage POST /api/files/text-messages/remove {id:"..."}
func (h *FilesHandler) RemoveTextMessage(c *gin.Context) {
	var req struct {
		ID string `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if err := h.svc.DeleteTextMessage(req.ID); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			c.JSON(http.StatusNotFound, gin.H{"error": "消息不存在"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func percent(used, total int64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) / float64(total) * 100
}
