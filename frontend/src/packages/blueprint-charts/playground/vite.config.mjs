import {createReadStream} from 'node:fs'
import {readFile} from 'node:fs/promises'
import {fileURLToPath} from 'node:url'
import {defineConfig} from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwind from 'tailwindcss'
import autoprefixer from 'autoprefixer'
import theme from '../../../../tailwind.config.cjs'

// 独立测试入口复用前端依赖和源码，开发时直接加载本包的分析 Worker，并按需提供图鉴物品图集。
const local = path => fileURLToPath(new URL(path, import.meta.url))
const iconSpriteFile = local('../../../../public/encyclopedia-icons/icons.webp')

const encyclopediaIconsPlugin = {
  name: 'blueprint-charts-encyclopedia-icons',
  configureServer(server) {
    server.middlewares.use((req, res, next) => {
      if (req.url?.split('?')[0] !== '/encyclopedia-icons/icons.webp') return next()
      res.setHeader('Content-Type', 'image/webp')
      res.setHeader('Cache-Control', 'public, max-age=3600')
      createReadStream(iconSpriteFile).on('error', next).pipe(res)
    })
  },
  async generateBundle() {
    this.emitFile({
      type: 'asset',
      fileName: 'encyclopedia-icons/icons.webp',
      source: await readFile(iconSpriteFile),
    })
  },
}

export default defineConfig({
  root: local('.'),
  base: './',
  publicDir: false,
  plugins: [vue(), encyclopediaIconsPlugin],
  css: {postcss: {plugins: [
    tailwind({...theme, content: [local('Playground.vue').replaceAll('\\', '/')]}),
    autoprefixer(),
  ]}},
  cacheDir: local('../../../../node_modules/.vite-blueprint-charts'),
  server: {host: '127.0.0.1', port: 48736, strictPort: true, fs: {allow: [local('../../../../')]}},
  build: {outDir: local('../../../../.cache/blueprint-charts-playground'), emptyOutDir: true},
})
