import {build} from 'vite'
import {fileURLToPath} from 'node:url'
import {join} from 'node:path'
import {cp, mkdir, mkdtemp, rename, rm} from 'node:fs/promises'
import {offlinePage} from './offline.mjs'
import {standalone} from './standalone.mjs'

// =============== 可独立运行的预览包 ===============
// 单独指定入口和产物目录，沿用正式构建的模型压缩和依赖处理，不覆盖 Wails 嵌入的 dist。
const root = fileURLToPath(new URL('../../', import.meta.url))
const destination = join(root, '.cache/builder-preview')
const live = process.argv.includes('--live')
const clean = process.argv.includes('--compact')
await mkdir(join(root, '.cache'), {recursive: true})
const outDir = clean
  ? join(root, '.cache/builder-compact')
  : live
    ? await mkdtemp(join(root, '.cache/builder-next-'))
    : destination
try {
  await build({
    mode: 'builder-preview',
    root,
    build: {
      outDir,
      copyPublicDir: false,
      emptyOutDir: true,
      rolldownOptions: {input: join(root, 'blueprint-builder.html')},
    },
    plugins: [standalone(root)],
  })
  if (process.argv.includes('--offline')) await offlinePage(root, outDir)
  if (live) {
    // 预览服务正在运行时先补齐新资源，最后再原子替换 HTML；保留旧指纹文件，已打开的工程仍可加载原版本依赖。
    const page = 'blueprint-builder.html'
    await cp(outDir, destination, {recursive: true, filter: (file) => file !== join(outDir, page)})
    const entry = join(destination, page + '.' + process.pid + '.tmp')
    await cp(join(outDir, page), entry)
    await rename(entry, join(destination, page))
  }
} finally {
  if (live && !clean) await rm(outDir, {recursive: true, force: true})
}
