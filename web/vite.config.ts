import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The build is embedded into the Go binary (internal/webui, build tag "embedui").
// In development, run `deplens ui -port 4000 -no-open` and proxy the API to it:
//   DEPLENS_API=http://127.0.0.1:4000 pnpm dev
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
    sourcemap: false,
    // Served from localhost and embedded in the binary: one bundle is fine.
    chunkSizeWarningLimit: 1024,
  },
  server: {
    proxy: {
      '/api': { target: process.env.DEPLENS_API ?? 'http://127.0.0.1:4000' },
    },
  },
})
