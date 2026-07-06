package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/interfaces"
)

type InterfacesHandler struct {
	svc *interfaces.Service
}

func NewInterfacesHandler(svc *interfaces.Service) *InterfacesHandler {
	return &InterfacesHandler{svc: svc}
}

func (h *InterfacesHandler) Register(authed *gin.RouterGroup) {
	authed.GET("/interfaces", h.Snapshot)
}

func (h *InterfacesHandler) Snapshot(c *gin.Context) {
	snapshot, err := h.svc.Snapshot()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, snapshot)
}
