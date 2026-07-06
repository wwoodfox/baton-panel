package ws

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"baton-panel/internal/service/system"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// Hub 是仪表盘实时推送的中央：定时广播系统快照给所有连接客户端。
type Hub struct {
	mu    sync.RWMutex
	conns map[*websocket.Conn]struct{}
	col   *system.Collector
}

func NewHub(col *system.Collector) *Hub {
	return &Hub{
		conns: make(map[*websocket.Conn]struct{}),
		col:   col,
	}
}

// Run 启动广播循环，间隔由 d 决定。
func (h *Hub) Run(d time.Duration) {
	tk := time.NewTicker(d)
	defer tk.Stop()
	for range tk.C {
		stats := h.col.Collect()
		data, err := json.Marshal(stats)
		if err != nil {
			continue
		}
		h.mu.RLock()
		for c := range h.conns {
			if err := c.WriteMessage(websocket.TextMessage, data); err != nil {
				go h.remove(c)
			}
		}
		h.mu.RUnlock()
	}
}

func (h *Hub) add(c *websocket.Conn) {
	h.mu.Lock()
	h.conns[c] = struct{}{}
	h.mu.Unlock()
}

func (h *Hub) remove(c *websocket.Conn) {
	h.mu.Lock()
	delete(h.conns, c)
	c.Close()
	h.mu.Unlock()
}

// ServeWS 处理 /api/ws/dashboard 连接。
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	h.add(c)
	// 立即推一次，避免前端等待下一个刷新周期
	if stats, err := json.Marshal(h.col.Collect()); err == nil {
		c.WriteMessage(websocket.TextMessage, stats)
	}
	// 读循环：丢弃客户端发来的任何消息（ping/pong 由底层处理）
	go func() {
		defer h.remove(c)
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}()
}
