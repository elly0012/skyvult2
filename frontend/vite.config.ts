import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { brotliCompressSync, constants, gzipSync } from 'node:zlib'

/**
 * Writes .br and .gz next to every text file in dist (JS, CSS, HTML, SVG, JSON) so the server
 * can send them as-is (nginx: brotli_static / gzip_static on). Images and audio are already compressed.
 */
function precompress(): Plugin {
  return {
    name: 'precompress',
    apply: 'build',
    closeBundle() {
      const walk = (dir: string): string[] => readdirSync(dir).flatMap(f => {
        const p = join(dir, f)
        return statSync(p).isDirectory() ? walk(p) : [p]
      })
      for (const file of walk('dist')) {
        if (!/\.(js|css|html|svg|json|txt)$/.test(file)) continue
        const raw = readFileSync(file)
        if (raw.length < 1024) continue
        writeFileSync(`${file}.br`, brotliCompressSync(raw, { params: { [constants.BROTLI_PARAM_QUALITY]: 11 } }))
        writeFileSync(`${file}.gz`, gzipSync(raw, { level: 9 }))
      }
    },
  }
}

// In dev, /api and /ws are proxied to the backend when VITE_API_URL is unset
// and BACKEND points at it, e.g. BACKEND=http://192.168.1.20:8080 npm run dev
const backend = process.env.BACKEND

export default defineConfig({
  plugins: [react(), precompress()],
  build: {
    // Oldest browsers we support: iOS/Safari 14, Chrome/Android 87, Firefox 78, Edge 88.
    // esbuild lowers newer syntax (?., ??, class fields…) for them.
    target: ['es2020', 'safari14', 'ios14', 'chrome87', 'edge88', 'firefox78'],
    cssTarget: ['safari14', 'ios14', 'chrome87', 'edge88', 'firefox78'],
    assetsInlineLimit: 2048,
    rollupOptions: {
      output: {
        // React rarely changes: its own long-cached file, so app updates stay small.
        manualChunks: id =>
          /node_modules[\\/](react|react-dom|scheduler)[\\/]/.test(id) ? 'react'
            : /node_modules[\\/]lucide-react[\\/]/.test(id) ? 'icons' : undefined,
        // No micro-files (single icons etc.): merge anything under ~8 KB into a neighbour.
        experimentalMinChunkSize: 8_000,
      },
    },
  },
  server: {
    host: true,
    proxy: backend
      ? { '/api': backend, '/ws': { target: backend, ws: true } }
      : undefined,
  },
})
