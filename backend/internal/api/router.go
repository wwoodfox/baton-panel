package api

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/auth"
	"baton-panel/internal/config"
	"baton-panel/internal/ws"
)

// Handler 持有所有路由共享的依赖。
type Handler struct {
	cfg   *config.Config
	auth  *auth.Service
	webFS fs.FS
}

func NewHandler(cfg *config.Config, authSvc *auth.Service, webFS fs.FS) *Handler {
	return &Handler{cfg: cfg, auth: authSvc, webFS: webFS}
}

// Register 把所有路由挂到 r 上。
// statsH 提供单次快照；hub 提供仪表盘 WS 推送；termShell 用于终端 WS。
// filesH/wifiH/modemH/proxyH 为各模块 handler，可为 nil（未启用）。
func (h *Handler) Register(r *gin.Engine, statsH *StatsHandler, hub *ws.Hub, termShell string, filesH *FilesHandler, wifiH *WifiHandler, modemH *ModemHandler, interfacesH *InterfacesHandler, proxyH *ProxyHandler, locationH *LocationHandler, wifiCallingH *WiFiCallingHandler) {
	api := r.Group("/api")
	{
		api.POST("/login", h.Login)
		api.GET("/stats", h.AuthMiddleware(), statsH.Stats)
		api.POST("/password", h.AuthMiddleware(), h.ChangePassword)
		api.POST("/power", h.AuthMiddleware(), h.Power)
		authed := api.Group("", h.AuthMiddleware())
		if filesH != nil {
			filesH.Register(authed)
			// download 单独挂到根 api 组，用 WSAuth（query token），避免被 AuthMiddleware 拦
			filesH.RegisterDownload(api, h.WSAuth())
		}
		if wifiH != nil {
			wifiH.Register(authed)
		}
		if modemH != nil {
			modemH.Register(authed)
		}
		if interfacesH != nil {
			interfacesH.Register(authed)
		}
		if proxyH != nil {
			proxyH.Register(authed)
		}
		if locationH != nil {
			locationH.Register(authed)
			locationH.RegisterDownload(api, h.WSAuth())
		}
		if wifiCallingH != nil {
			wifiCallingH.Register(authed)
		}
	}

	// WebSocket 路由：需要鉴权（query 或 header 带 token）
	r.GET("/api/ws/dashboard", h.WSAuth(), gin.WrapF(hub.ServeWS))
	r.GET("/api/ws/terminal", h.WSAuth(), func(c *gin.Context) {
		ws.ServeTerm(c.Writer, c.Request, termShell)
	})

	// 静态前端由 embed 提供，挂在根（NoRoute 兜底 SPA）
	r.NoRoute(h.serveSPA)
}

// WSAuth 校验 WS 连接：优先 query 参数 token，其次 Authorization header。
func (h *Handler) WSAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.Query("token")
		if token == "" {
			if a := c.GetHeader("Authorization"); strings.HasPrefix(a, "Bearer ") {
				token = strings.TrimPrefix(a, "Bearer ")
			}
		}
		if _, err := h.auth.Verify(token); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}
		c.Next()
	}
}

// serveSPA 提供前端单页应用：先尝试文件，回退 index.html。
func (h *Handler) serveSPA(c *gin.Context) {
	p := strings.TrimPrefix(c.Request.URL.Path, "/")
	if p == "" {
		p = "index.html"
	}
	// 嵌入 FS 的文件名不带前导 /
	if _, err := fs.Stat(h.webFS, p); err != nil {
		p = "index.html"
	}
	data, err := fs.ReadFile(h.webFS, p)
	if err != nil {
		c.String(http.StatusNotFound, "not found")
		return
	}
	// 简单设置 content-type：html 走 text/html，其余靠嗅探
	if p == "index.html" {
		c.Header("Content-Type", "text/html; charset=utf-8")
	}
	c.Data(http.StatusOK, contentTypeFor(p), data)
}

func contentTypeFor(p string) string {
	switch {
	case strings.HasSuffix(p, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(p, ".js"):
		return "application/javascript; charset=utf-8"
	case strings.HasSuffix(p, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(p, ".json"):
		return "application/json; charset=utf-8"
	case strings.HasSuffix(p, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(p, ".png"):
		return "image/png"
	case strings.HasSuffix(p, ".jpg"), strings.HasSuffix(p, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(p, ".woff2"):
		return "font/woff2"
	case strings.HasSuffix(p, ".woff"):
		return "font/woff"
	case strings.HasSuffix(p, ".ico"):
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}
