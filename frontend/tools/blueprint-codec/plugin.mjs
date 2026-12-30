import {execFile} from 'node:child_process'
import {readFile, mkdir} from 'node:fs/promises'
import {join} from 'node:path'
import {fileURLToPath} from 'node:url'
import {promisify} from 'node:util'

const execute = promisify(execFile)
const here = fileURLToPath(new URL('.', import.meta.url))
const cache = fileURLToPath(new URL('../../.cache/builder/', import.meta.url))

// =============== 独立网页预览 ===============
// 预览使用与桌面端相同的 Go 包。在本地编译后只提供三项固定资源，编译参数和文件路径不接收浏览器输入。
export async function codecAssets() {
  const {stdout} = await execute('go', ['env', 'GOROOT'], {cwd: here})
  const path = join(cache, 'codec.wasm')
  await mkdir(cache, {recursive: true})
  await execute('go', ['build', '-trimpath', '-ldflags=-s -w', '-o', path, '.'], {
    cwd: here,
    env: {...process.env, GOOS: 'js', GOARCH: 'wasm', CGO_ENABLED: '0'},
  })
  return {
    'worker.js': await readFile(join(here, 'worker.js')),
    'wasm_exec.js': await readFile(join(stdout.trim(), 'lib/wasm/wasm_exec.js')),
    'codec.wasm': await readFile(path),
  }
}

export function blueprintDevCodec() {
  return {
    name: 'blueprint-preview-codec',
    apply: 'serve',
    configureServer(server) {
      let output
      server.middlewares.use(async (req, res, next) => {
        if (req.method !== 'GET' || !req.url?.startsWith('/_builder_codec/')) return next()
        const file = req.url.split('?')[0].slice('/_builder_codec/'.length)
        if (!['worker.js', 'wasm_exec.js', 'codec.wasm'].includes(file)) return next()
        try {
          const bytes = (await (output ??= codecAssets()))[file]
          res.setHeader('Content-Type', file.endsWith('.js') ? 'text/javascript' : 'application/wasm')
          res.setHeader('Cache-Control', 'no-store')
          res.end(bytes)
        } catch (e) {
          output = undefined
          next(e)
        }
      })
    },
  }
}
