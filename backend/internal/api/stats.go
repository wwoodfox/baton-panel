package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"baton-panel/internal/service/system"
)

// StatsHandler 持有 collector，提供一次性快照接口。
type StatsHandler struct {
	col *system.Collector
}

func NewStatsHandler(col *system.Collector) *StatsHandler {
	return &StatsHandler{col: col}
}

// Stats GET /api/stats —— 返回单次系统快照（供非 WS 场景或首次加载）
func (h *StatsHandler) Stats(c *gin.Context) {
	stats := h.col.Collect()
	c.JSON(http.StatusOK, stats)
}
