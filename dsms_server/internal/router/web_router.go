package router

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"dsms-server/web"
)

// RegisterWebRoutes 托管前端静态文件。
// 路由结构：
//
//	/                → landing/index.html（落地页）
//	/assets/*        → landing/assets/*（落地页静态资源）
//	/login/assets/*  → login/assets/*（React SPA JS/CSS 等静态资源）
//	其他所有非 /api/ 路径 → login/index.html（React SPA 回退，覆盖所有前端路由）
//	/api/ 前缀未知路径 → JSON 404
func RegisterWebRoutes(r *gin.Engine) {
	landing, err := web.LandingFS()
	if err != nil {
		landing = nil
	}
	login, err := web.LoginFS()
	if err != nil {
		login = nil
	}

	// —— 落地页 ——
	if landing != nil {
		landingAssets, _ := fs.Sub(landing, "assets")
		landingFileServer := http.FileServer(http.FS(landingAssets))

		r.GET("/", func(c *gin.Context) {
			http.ServeFileFS(c.Writer, c.Request, landing, "index.html")
		})
		r.GET("/assets/*filepath", func(c *gin.Context) {
			c.Request.URL.Path = c.Param("filepath")
			landingFileServer.ServeHTTP(c.Writer, c.Request)
		})
	}

	// —— React SPA 静态资源 ——
	if login != nil {
		loginAssets, _ := fs.Sub(login, "assets")
		loginFileServer := http.FileServer(http.FS(loginAssets))

		r.GET("/login/assets/*filepath", func(c *gin.Context) {
			c.Request.URL.Path = c.Param("filepath")
			loginFileServer.ServeHTTP(c.Writer, c.Request)
		})
	}

	// —— NoRoute：所有非 API 路径回退到 SPA（覆盖 /admin/*, /login, /dashboard 等所有前端路由） ——
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path

		// API 路径返回 JSON 404
		if strings.HasPrefix(p, "/api/") || p == "/health" || p == "/metrics" {
			c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "接口不存在"})
			return
		}

		// 所有其他路径 → React SPA（/login, /admin/*, /dashboard 等）
		if login != nil {
			http.ServeFileFS(c.Writer, c.Request, login, "index.html")
			return
		}

		c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": "页面不存在"})
	})
}
