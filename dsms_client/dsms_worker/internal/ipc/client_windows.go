//go:build windows

// Package ipc Windows Named Pipe 客户端
package ipc

import (
	"net"

	"github.com/Microsoft/go-winio"
)

// dialIpc 建立 Named Pipe 连接（Windows）
// 路径格式：\\.\pipe\dsms
func dialIpc(path string) (net.Conn, error) {
	timeout := defaultTimeout
	return winio.DialPipe(path, &timeout)
}