import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// The admin console is served under /admin/ by the SMPlayer server; it shares
// nothing with the player in web/ but the JSON API.
export default defineConfig({
  base: '/admin/',
  plugins: [vue()],
  build: { outDir: 'dist', emptyOutDir: true },
  server: {
    port: 5174,
    proxy: { '/api': process.env.MUSIC_API ?? 'http://127.0.0.1:18100' },
  },
})
