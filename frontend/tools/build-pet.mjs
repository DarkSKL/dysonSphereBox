import { mkdir, mkdtemp, readFile, rename, rmdir, unlink, writeFile } from 'node:fs/promises'
import { dirname, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

// 文件职责：把悬浮球、内置渲染器和 Vue 工具占位组件打成原生宿主可直接打开的单页。
// 使用：开发、独立验证与发布流程均以单独进程执行，主包完成清理后再写入。
// 边界：开发外壳也不提供 Node 环境或热更新客户端，固定在本进程使用生产编译。
// Vue 编译器在导入时读取环境，必须先确定模式，避免开发启动时内联调试分支。
process.env.NODE_ENV = 'production'
const [{ build }, { default: vue }] = await Promise.all([import('vite'), import('@vitejs/plugin-vue')])
const frontend = fileURLToPath(new URL('../', import.meta.url))
const maxBytes = 512 * 1024
const templateFile = resolve(frontend, 'pet-overlay.html')
const target = resolve(frontend, process.argv[2] ?? 'dist/pet-overlay.html')
// 独立验收可另存 HTML，但不能用参数覆盖主窗入口或悬浮页模板。
if (process.argv.length > 3 || !target.endsWith('.html')
  || [templateFile, resolve(frontend, 'index.html'), resolve(frontend, 'dist/index.html')].some(file => !relative(file, target))) {
  throw new Error('请指定独立的悬浮宠物 HTML 输出路径')
}

// 独立构建只写一个 HTML。生产主包清理 dist 后调用，开发启动也可直接调用。
const result = await build({
  root: frontend,
  // 只编译悬浮入口显式引用的模块，隔离主窗路由、自动声明和本地环境文件。
  configFile: false,
  envDir: false,
  plugins: [vue()],
  define: { 'process.env.NODE_ENV': JSON.stringify('production') },
  publicDir: false,
  logLevel: 'warn',
  css: { postcss: { plugins: [] } },
  build: {
    write: false,
    emptyOutDir: false,
    cssCodeSplit: false,
    target: 'es2022',
    minify: true,
    lib: {
      entry: resolve(frontend, 'src/pet/overlay/main.ts'),
      name: 'DysonSphereBoxPet',
      formats: ['iife'],
    },
  },
})

const output = Array.isArray(result) ? result.flatMap(bundle => bundle.output) : result.output
const scripts = output.filter(file => file.type === 'chunk')
const styles = output.filter(file => file.type === 'asset' && file.fileName.endsWith('.css'))
if (output.length !== 2 || scripts.length !== 1 || styles.length !== 1
  || scripts[0].imports.length || scripts[0].dynamicImports.length) {
  throw new Error('悬浮宠物需要一个脚本和一个样式，且两者均须可内联')
}

// 占位页独立于主窗启动流程，检查是否误带路由或开发服务器运行时。
const script = scripts[0]
if (script.moduleIds.some(id => /\/(?:src\/(?:App\.vue|main\.ts|router\.ts)|node_modules\/vue-router\/)/.test(id.replaceAll('\\', '/')))
  || /\bprocess\.env\b|\b__VUE_HMR_RUNTIME__\b|\/@vite\/client|\bimport\.meta\b/.test(script.code)) {
  throw new Error('悬浮宠物包含主窗入口、路由或开发环境依赖，请检查工具的导入路径')
}

const template = await readFile(templateFile, 'utf8')
if (template.split('<!-- PET_STYLE -->').length !== 2 || template.split('<!-- PET_SCRIPT -->').length !== 2
  || /<(?:script|link)\b/i.test(template)) {
  throw new Error('悬浮宠物模板只允许各一个样式和脚本内联位置')
}
const html = template
  .replace('<!-- PET_STYLE -->', () => '<style>' + Buffer.from(styles[0].source).toString('utf8').replace(/<\/style/gi, '<\\/style') + '</style>')
  .replace('<!-- PET_SCRIPT -->', () => '<script>' + script.code.replace(/<\/script/gi, '<\\/script') + '</script>')
const bytes = Buffer.byteLength(html)
if (bytes > maxBytes) throw new Error(`悬浮宠物 HTML 超出体积预算（${bytes} 字节）`)

// 内容不变时不更新时间戳，避免重复启动开发服务时引发额外的文件事件。
const existing = await readFile(target, 'utf8').catch(error => {
  if (error.code !== 'ENOENT') throw error
})
if (html !== existing) {
  await mkdir(dirname(target), { recursive: true })
  // Go 通过 all:frontend/dist 嵌入隐藏文件，暂存页也必须避开 dist。
  const cache = resolve(frontend, '.cache')
  await mkdir(cache, { recursive: true })
  const staging = await mkdtemp(resolve(cache, 'pet-'))
  const next = resolve(staging, 'pet-overlay.html')
  try {
    // 写完后才替换目标，开发宿主读取时可得到完整的一版。
    await writeFile(next, html, 'utf8')
    // Windows 上宿主或扫描程序可能短暂占用旧文件，始终保留上一份完整页面。
    for (let attempt = 0; ; attempt++) {
      try {
        await rename(next, target)
        break
      } catch (error) {
        if (!['EACCES', 'EPERM', 'EBUSY'].includes(error.code) || attempt >= 5) throw error
        await new Promise(done => setTimeout(done, 60))
      }
    }
  } finally {
    await unlink(next).catch(error => { if (error.code !== 'ENOENT') throw error })
    await rmdir(staging).catch(error => { if (error.code !== 'ENOENT') throw error })
  }
}
console.log(`[pet] 已生成 ${target}（${bytes} 字节）`)
