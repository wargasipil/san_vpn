import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import wails from '@wailsio/runtime/plugins/vite'
import { colorModeScript } from '@wargasipil/san-ui-kit/theme'

// `wails3 dev` starts this dev server and points the window at it. The
// built app embeds dist/ instead. public/.gitkeep is copied into dist/ on
// every build, so the committed dist/.gitkeep (which go:embed needs on a
// fresh clone) is never left deleted.
//
// `npm run dev:fake` runs it in the `fake` mode: the screens on an in-memory
// backend, for a look in a plain browser (see src/main.tsx).
export default defineConfig({
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [
    react(),
    wails('./bindings'),
    // The stored colour mode before the first paint: no white flash in dark.
    { name: 'color-mode', transformIndexHtml: () => [{ tag: 'script', children: colorModeScript(), injectTo: 'head-prepend' }] },
  ],
  // One bundle of about 850 kB (Chakra and the kit): the exe embeds it and
  // the window loads it from memory, so its size costs nothing to fetch.
  build: { chunkSizeWarningLimit: 1200 },
})
