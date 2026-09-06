package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/proxy"
)

type ProxyHandler struct {
	svc           proxy.Controller
	catalog       proxy.Catalog
	clients       proxy.ClientPolicy
	subscriptions proxy.SubscriptionCatalog
}

func NewProxyHandler(svc proxy.Controller, catalogs ...proxy.Catalog) *ProxyHandler {
	handler := &ProxyHandler{svc: svc}
	if len(catalogs) > 0 {
		handler.catalog = catalogs[0]
		if clients, ok := catalogs[0].(proxy.ClientPolicy); ok {
			handler.clients = clients
		}
		if subscriptions, ok := catalogs[0].(proxy.SubscriptionCatalog); ok {
			handler.subscriptions = subscriptions
		}
	}
	return handler
}

func (h *ProxyHandler) Register(rg *gin.RouterGroup) {
	rg.GET("/proxy/status", h.Status)
	rg.POST("/proxy/select", h.Select)
	rg.POST("/proxy/toggle", h.Toggle)
	if h.catalog != nil {
		rg.GET("/proxy/nodes", h.ListNodes)
		rg.POST("/proxy/nodes", h.AddNode)
		rg.DELETE("/proxy/nodes/:node", h.DeleteNode)
	}
	if h.subscriptions != nil {
		rg.GET("/proxy/subscriptions", h.ListSubscriptions)
		rg.POST("/proxy/subscriptions", h.AddSubscription)
		rg.POST("/proxy/subscriptions/:id/refresh", h.RefreshSubscription)
		rg.DELETE("/proxy/subscriptions/:id", h.DeleteSubscription)
	}
	if h.clients != nil {
		rg.GET("/proxy/direct-clients", h.ListDirectClients)
		rg.POST("/proxy/direct-clients", h.AddDirectClient)
		rg.DELETE("/proxy/direct-clients/:ip", h.DeleteDirectClient)
	}
}

func (h *ProxyHandler) Status(c *gin.Context) {
	status, err := h.svc.Status(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *ProxyHandler) Select(c *gin.Context) {
	var req struct {
		Node string `json:"node"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Node == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择代理节点"})
		return
	}
	status, err := h.svc.Select(c.Request.Context(), req.Node)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *ProxyHandler) Toggle(c *gin.Context) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定代理开关状态"})
		return
	}
	status, err := h.svc.SetEnabled(c.Request.Context(), *req.Enabled)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *ProxyHandler) ListNodes(c *gin.Context) {
	nodes, err := h.catalog.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"nodes": nodes})
}

func (h *ProxyHandler) AddNode(c *gin.Context) {
	var req struct {
		URI string `json:"uri"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.URI == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供代理链接"})
		return
	}
	node, err := h.catalog.Add(c.Request.Context(), req.URI)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, node)
}

func (h *ProxyHandler) DeleteNode(c *gin.Context) {
	tag := c.Param("node")
	status, err := h.svc.Status(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	if status.Enabled && status.Selected == tag {
		c.JSON(http.StatusConflict, gin.H{"error": "正在使用此节点，请先切换到其他节点"})
		return
	}
	if err := h.catalog.Delete(c.Request.Context(), tag); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProxyHandler) ListSubscriptions(c *gin.Context) {
	subscriptions, err := h.subscriptions.ListSubscriptions(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscriptions": subscriptions})
}

func (h *ProxyHandler) AddSubscription(c *gin.Context) {
	var req struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.URL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供订阅地址"})
		return
	}
	subscription, err := h.subscriptions.AddSubscription(c.Request.Context(), req.Name, req.URL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, subscription)
}

func (h *ProxyHandler) RefreshSubscription(c *gin.Context) {
	subscription, err := h.subscriptions.RefreshSubscription(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, subscription)
}

func (h *ProxyHandler) DeleteSubscription(c *gin.Context) {
	if err := h.subscriptions.DeleteSubscription(c.Request.Context(), c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProxyHandler) ListDirectClients(c *gin.Context) {
	clients, err := h.clients.ListDirectClients(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"clients": clients})
}

func (h *ProxyHandler) AddDirectClient(c *gin.Context) {
	var req struct {
		IP string `json:"ip"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.IP == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择客户端"})
		return
	}
	client, err := h.clients.AddDirectClient(c.Request.Context(), req.IP)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, client)
}

func (h *ProxyHandler) DeleteDirectClient(c *gin.Context) {
	if err := h.clients.DeleteDirectClient(c.Request.Context(), c.Param("ip")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}
