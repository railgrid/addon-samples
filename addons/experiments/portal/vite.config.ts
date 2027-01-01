import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { existsSync } from 'fs'
import { resolve } from 'path'

const vendored = resolve(__dirname, 'src')
const portal = existsSync(resolve(vendored, 'portalkit')) ? vendored : resolve(__dirname, '../../../../portal/src')

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: { '@portal': portal },
    dedupe: ['vue', 'lucide-vue-next', 'dompurify', 'marked'],
  },
  define: {
    'process.env.NODE_ENV': JSON.stringify('production'),
    __VUE_OPTIONS_API__: 'false',
    __VUE_PROD_DEVTOOLS__: 'false',
    __VUE_PROD_HYDRATION_MISMATCH_DETAILS__: 'false',
  },
  build: {
    outDir: 'dist',
    emptyOutDir: false,
    target: 'es2022',
    cssCodeSplit: false,
    lib: {
      entry: 'src/main.ts',
      formats: ['iife'],
      name: 'RailgridAddonExperiments',
      fileName: () => 'main.js',
    },
    rollupOptions: { output: { inlineDynamicImports: true } },
  },
})
