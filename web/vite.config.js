import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, URL } from 'node:url'

const outDir = fileURLToPath(new URL('../internal/webui/dist', import.meta.url))

// emptyOutDir 会清空 dist；构建结束后补回 .gitkeep，保证仓库在未构建时 go:embed all:dist 也能通过编译
function keepDistPlaceholder() {
  return {
    name: 'framecut-keep-dist-placeholder',
    closeBundle() {
      fs.mkdirSync(outDir, { recursive: true })
      fs.writeFileSync(path.join(outDir, '.gitkeep'), '')
    },
  }
}

export default defineConfig({
  plugins: [vue(), keepDistPlaceholder()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8787',
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir,
    emptyOutDir: true,
    assetsInlineLimit: 4096,
  },
})
