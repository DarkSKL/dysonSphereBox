import {readFile, readdir, mkdir, writeFile} from 'node:fs/promises'
import {join} from 'node:path'
import zlib from 'node:zlib'
import {fileURLToPath} from 'node:url'
import {build} from 'vite'
import {encodePrintable, decodePrintable} from './printable.mjs'
import {Zip, ZipPassThrough} from 'three/examples/jsm/libs/fflate.module.js'

// =============== 离线解包器 ===============
// 新版 Node 使用 Zstandard。早期工具链仍然可以产出兼容的 gzip 单文件。桌面和在线预览不包含这个 Worker。
async function decoderScript() {
  if (!zlib.zstdCompressSync) return ''
  const result = await build({
    configFile: false,
    logLevel: 'error',
    build: {
      write: false,
      copyPublicDir: false,
      lib: {entry: fileURLToPath(new URL('./inflate.js', import.meta.url)), formats: ['iife'], name: 'BuilderUnpack'},
    },
  })
  const code = result[0].output[0]?.code
  if (!code || /<\/script/i.test(code)) throw Error('离线解包器生成失败')
  return code
}
function compress(raw, zstd) {
  if (!zstd) return zlib.gzipSync(raw, {level: 9})
  return zlib.zstdCompressSync(raw, {params: {[zlib.constants.ZSTD_c_compressionLevel]: 22}})
}

// 单页在此处已经完整生成。让 Node 一次压缩全页，ZIP 文件名、校验和、目录由 fflate 生成。
class PageEntry extends ZipPassThrough {
  compression = 8
  process(chunk, final) {
    if (!final) throw Error('离线版应一次写入整页')
    this.ondata(null, zlib.deflateRawSync(chunk, {level: 9, memLevel: 9}), true)
  }
}
function packageZip(files) {
  const chunks = []
  const zip = new Zip((error, chunk) => {
    if (error) throw error
    chunks.push(chunk)
  })
  for (const [name, data] of Object.entries(files)) {
    const file = new PageEntry(name)
    zip.add(file)
    file.push(data, true)
  }
  zip.end()
  return Buffer.concat(chunks)
}

// =============== 独立接入示例 ===============
// 复用已经生成的单页，示例、类型和文档仅供宿主开发者使用，不增加最终嵌入页面的体积。
async function buildSdk(root, html) {
  const out = join(root, '.cache/builder-sdk')
  const src = join(root, 'tools/blueprint-sdk')
  const files = {'blueprint-builder.html': html}
  await mkdir(out, {recursive: true})
  for (const name of ['index.html', 'example.js', 'builder-client.js', 'serve.mjs', 'README.md']) {
    files[name] = await readFile(join(src, name))
  }
  const contract = await readFile(join(root, 'src/packages/blueprint-builder/api/contract.ts'), 'utf8')
  const client = await readFile(join(src, 'builder-client.d.ts'), 'utf8')
  const start = client.indexOf('export declare function connectBuilder')
  if (start < 0) throw Error('缺少宿主客户端类型声明')
  files['builder-client.d.ts'] = Buffer.from(contract + '\n' + client.slice(start))
  await Promise.all(Object.entries(files).map(([name, data]) => writeFile(join(out, name), data)))
  await writeFile(join(root, '.cache/builder-offline/blueprint-builder-sdk.zip'), packageZip(files))
}

// =============== 可移动单文件 ===============
// 打包目录由本次全新生成，禁止把预览服务目录下遗留的版本混入。入口和 Worker 由文件类型选择，脚本内容不作字符串替换。
export async function offlinePage(root, outDir) {
  const files = (await readdir(outDir, {recursive: true, withFileTypes: true}))
    .filter((e) => e.isFile())
    .map((e) => join(e.parentPath, e.name).slice(outDir.length).replaceAll('\\', '/'))
    .sort()
  const decoder = await decoderScript()
  let wasmSize = 0
  const manifest = [],
    bodies = [],
    notices = []
  const seen = new Set()
  for (const path of files) {
    let data = await readFile(join(outDir, path))
    let key = path,
      type = ''
    if (path.endsWith('.txt')) {
      notices.push(data.toString('utf8'))
      continue
    }
    if (path === '/blueprint-builder.html') continue
    if (path.endsWith('.glb')) type = 'model/gltf-binary'
    else if (path.endsWith('.avif')) type = 'image/avif'
    else if (path.endsWith('.webp')) type = 'image/webp'
    else if (path.endsWith('.wasm.gz')) {
      if (decoder) {
        const raw = zlib.gunzipSync(data)
        wasmSize = raw.length
        data = compress(raw, true)
      }
    } else if (path.startsWith('/assets/blueprint-builder-') && path.endsWith('.js')) {
      key = 'entry'
      type = 'text/javascript'
    } else if (path.startsWith('/assets/model-detail.worker-') && path.endsWith('.js')) {
      key = 'detail'
      type = 'text/javascript'
    } else if (path.endsWith('.css')) key = 'style'
    else if (!path.startsWith('/_builder_codec/') || !path.endsWith('.js'))
      throw Error('没有匹配的离线资源类型 ' + path)
    if (seen.has(key)) throw Error('离线资源重名 ' + key)
    seen.add(key)
    manifest.push([key, data.length, type])
    bodies.push(data)
  }
  for (const name of [
    'entry',
    'detail',
    'style',
    '/_builder_codec/worker.js',
    '/_builder_codec/wasm_exec.js',
    '/_builder_codec/codec.wasm.gz',
    '/encyclopedia-icons/icons.avif',
  ])
    if (!seen.has(name)) throw Error('离线版缺少资源 ' + name)
  for (const name of ['three', 'vue', '@lucide/vue'])
    notices.push(await readFile(join(root, 'node_modules', name, 'LICENSE'), 'utf8'))
  const license = notices.join('\n\n')
  const index = Buffer.from(JSON.stringify(manifest))
  const header = Buffer.alloc(4)
  header.writeUInt32LE(index.length)
  const content = Buffer.concat([header, index, ...bodies])
  const packed = compress(content, !!decoder)
  const text = decoder ? encodePrintable(packed) : packed.toString('base64')
  if (decoder && (!packed.equals(decodePrintable(text, packed.length)) || text.includes('<')))
    throw Error('单页编码回读失败')
  const boot = await readFile(new URL('./offline-entry.js', import.meta.url), 'utf8')
  const html = Buffer.from(`<!doctype html>
<html lang="zh-CN" data-theme="dark"><head>
<meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><meta name="theme-color" content="#06142a">
<title>蓝图建造 · 戴森球盒子</title>
<style>html,body,#builder{width:100%;height:100%;margin:0;overflow:hidden;background:#02091a}#builder{display:grid;place-items:center;color:#bdeaff;font:14px system-ui,sans-serif}#builder[data-v-app]{display:block}</style>
</head><body>
<div id="builder">正在准备本机蓝图工作区…</div>
<template id="licenses">${license.replaceAll('&', '&amp;').replaceAll('<', '&lt;')}</template>
<script type="application/octet-stream" id="decoder" data-wasm="${wasmSize}">${decoder}</script>
<script type="application/octet-stream" id="package" data-size="${content.length}" data-bytes="${packed.length}">${text}</script>
<script>${boot}</script></body></html>`)
  const directory = join(root, '.cache/builder-offline')
  await mkdir(directory, {recursive: true})
  const archive = packageZip({'blueprint-builder.html': html})
  await writeFile(join(directory, 'blueprint-builder.html'), html)
  await writeFile(join(directory, 'blueprint-builder.zip'), archive)
  await buildSdk(root, html)
  console.log(
    `[builder] 单文件 ${(html.length / 1048576).toFixed(2)} MiB，压缩包 ${(archive.length / 1048576).toFixed(2)} MiB`,
  )
}
