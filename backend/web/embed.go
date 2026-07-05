package web

import (
	"embed"
	"io/fs"
)

//go:embed dist/*
var distFS embed.FS

// FS 返回前端 dist 目录的 fs.FS（路径不带 dist 前缀）。
// 若 dist 不存在（未构建前端），返回空 FS，调用方需自行兜底。
func FS() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		// 不应发生：dist 是编译期嵌入的
		return distFS
	}
	return sub
}
