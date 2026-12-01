import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// 大屏前端构建配置：输出到 dist，base 设为 /login（部署后由 Go embed 托管在 /login 前缀下）
export default defineConfig({
  plugins: [react()],
  base: '/login',
  build: {
    outDir: 'dist',
    emptyOutDir: false,  // WorkBuddy safe-delete 会拦截 Vite 自动清理
    chunkSizeWarningLimit: 1500,
    rollupOptions: {
      output: {
        manualChunks: {
          echarts: ['echarts'],
          react: ['react', 'react-dom'],
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      // 本地开发代理到测试服务器 API（服务器已启用 HTTPS，需关闭证书校验）
      '/api': {
        target: 'https://192.168.52.194:8080',
        changeOrigin: true,
        secure: false,
      },
    },
  },
})
