import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  build: { outDir: 'dist', emptyOutDir: true, chunkSizeWarningLimit: 800 },
  server: {
    proxy: { '/api': process.env.MUSIC_API ?? 'http://127.0.0.1:18100', '/rest': process.env.MUSIC_API ?? 'http://127.0.0.1:18100' },
  },
  test: { environment: 'jsdom' },
})
