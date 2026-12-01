// 本地大屏预览 mock 服务器：静态托管 dist + /api/v1 返回录制真实数据
// 用途：在本地无网络直连测试服务器的情况下，用真实 API 响应验证前端渲染
import http from 'node:http'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const DIST = path.join(__dirname, 'dist')
const MOCK = path.join(__dirname, 'mock')
const PORT = Number(process.env.PORT || 18090)

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript',
  '.css': 'text/css',
  '.json': 'application/json',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.ico': 'image/x-icon',
}

// API 路径 → mock 文件
const API_ROUTES = [
  [/^\/api\/v1\/admin\/auth\/login$/, 'login.json'],
  [/^\/api\/v1\/admin\/monitor\/overview$/, 'overview.json'],
  [/^\/api\/v1\/admin\/monitor\/realtime$/, 'realtime.json'],
  [/^\/api\/v1\/admin\/monitor\/load-events/, 'load_events.json'],
  [/^\/api\/v1\/admin\/monitor\/alerts/, 'alerts.json'],
  [/^\/api\/v1\/admin\/servers/, 'servers.json'],
  [/^\/api\/v1\/admin\/monitor\/servers\/.+\/trend/, 'trend.json'],
]

function readMock(name) {
  const p = path.join(MOCK, name)
  return fs.existsSync(p) ? fs.readFileSync(p) : JSON.stringify({ code: 'NOT_FOUND', message: 'mock 数据缺失', data: null })
}

function serveFile(res, filePath, fallbackHtml = false) {
  let p = filePath
  if (!fs.existsSync(p) || fs.statSync(p).isDirectory()) {
    if (fallbackHtml) p = path.join(DIST, 'index.html')
    else return false
  }
  const ext = path.extname(p).toLowerCase()
  res.writeHead(200, { 'Content-Type': MIME[ext] || 'application/octet-stream', 'Cache-Control': 'no-cache' })
  res.end(fs.readFileSync(p))
  return true
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url, `http://${req.headers.host}`)
  const pathname = url.pathname

  // 1) API 路由 → mock 数据
  if (pathname.startsWith('/api/')) {
    for (const [re, file] of API_ROUTES) {
      if (re.test(pathname)) {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(readMock(file))
        return
      }
    }
    res.writeHead(404, { 'Content-Type': 'application/json' })
    res.end(JSON.stringify({ code: 'NOT_FOUND', message: 'mock 未覆盖该接口', data: null }))
    return
  }

  // 2) 静态资源
  if (pathname === '/' || pathname === '/index.html') {
    serveFile(res, path.join(DIST, 'index.html'))
    return
  }
  if (serveFile(res, path.join(DIST, pathname.replace(/^\/+/, '')))) return

  // 3) SPA 回退
  serveFile(res, path.join(DIST, 'index.html'), true)
})

server.listen(PORT, '127.0.0.1', () => {
  console.log(`mock dashboard server: http://127.0.0.1:${PORT}`)
})
