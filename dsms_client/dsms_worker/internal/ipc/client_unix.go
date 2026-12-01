//go:build linux

// Package ipc Unix Socket 客户端（从 client.go 拆分）
package ipc

import (
	"net"
)

// dialIpc 建立 Unix Socket 连接（Linux）
func dialIpc(path string) (net.Conn, error) {
	return net.DialTimeout("unix", path, defaultTimeout)
}