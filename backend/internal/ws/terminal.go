package ws

import (
	"net/http"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"
)

// 终端 WS 消息协议（前端 ↔ 后端）
// {"type":"resize","cols":120,"rows":32}
// {"type":"input","data":"ls -la\n"}
// {"type":"ping"} / {"type":"pong"}
// 服务端发回：{"type":"output","data":"..."} 或 {"type":"exit"}

type termMsg struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

// ServeTerm 处理 /api/ws/terminal 连接，分配一个 pty + shell。
func ServeTerm(w http.ResponseWriter, r *http.Request, shell string) {
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()

	// 默认 shell
	if shell == "" {
		shell = "/bin/bash"
	}
	// 若 shell 不存在则退回 sh
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	ptmx, err := pty.Start(cmd)
	if err != nil {
		c.WriteJSON(termMsg{Type: "output", Data: "failed to start pty: " + err.Error()})
		return
	}
	defer ptmx.Close()

	var once sync.Once
	cleanup := func() {
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
		cmd.Wait()
	}

	// pty → websocket
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if e := c.WriteJSON(termMsg{Type: "output", Data: string(buf[:n])}); e != nil {
					return
				}
			}
			if err != nil {
				c.WriteJSON(termMsg{Type: "exit"})
				once.Do(cleanup)
				return
			}
		}
	}()

	// websocket → pty
	for {
		var m termMsg
		if err := c.ReadJSON(&m); err != nil {
			once.Do(cleanup)
			return
		}
		switch m.Type {
		case "input":
			ptmx.Write([]byte(m.Data))
		case "resize":
			if m.Cols > 0 && m.Rows > 0 {
				pty.Setsize(ptmx, &pty.Winsize{Cols: m.Cols, Rows: m.Rows})
			}
		case "ping":
			c.WriteJSON(termMsg{Type: "pong"})
		}
	}
}
