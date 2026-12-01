// Package web 内嵌前端构建产物，实现单二进制部署。
// - web/login/      → React SPA 控制台（登录页 /login）
// - web/landing/    → DSMS 落地页（首页 /）
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:login
var loginFS embed.FS

//go:embed all:landing
var landingFS embed.FS

// LoginFS 返回 login 子文件系统（React SPA）
func LoginFS() (fs.FS, error) {
	return fs.Sub(loginFS, "login")
}

// LandingFS 返回 landing 子文件系统（落地页）
func LandingFS() (fs.FS, error) {
	return fs.Sub(landingFS, "landing")
}