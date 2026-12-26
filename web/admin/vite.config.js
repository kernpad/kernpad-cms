import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// 后台固定挂在 /admin/ 下，构建产物嵌入 Go 二进制。
export default defineConfig({
  base: '/admin/',
  plugins: [vue()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 1800
  },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://127.0.0.1:8080', changeOrigin: true }
    }
  }
})
