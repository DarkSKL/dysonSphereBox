import {createServer} from 'node:http'
import {readFile} from 'node:fs/promises'

// 本地预览只开放 SDK 包内的静态文件，不读取工程目录或用户目录。
const files = new Map([
  ['index.html', 'text/html; charset=utf-8'],
  ['blueprint-builder.html', 'text/html; charset=utf-8'],
  ['builder-client.js', 'text/javascript; charset=utf-8'],
  ['example.js', 'text/javascript; charset=utf-8'],
  ['builder-client.d.ts', 'text/plain; charset=utf-8'],
  ['README.md', 'text/plain; charset=utf-8'],
])
const server = createServer(async (req, res) => {
  const url = req.url.split('?')[0]
  const file = url === '/' ? 'index.html' : url.slice(1)
  if (!files.has(file) || !['GET', 'HEAD'].includes(req.method)) {
    res.writeHead(404).end()
    return
  }
  try {
    const data = await readFile(new URL(file, import.meta.url))
    res.writeHead(200, {
      'Content-Type': files.get(file),
      'Content-Length': data.length,
      'Cache-Control': 'no-store',
      'X-Content-Type-Options': 'nosniff',
    })
    res.end(req.method === 'HEAD' ? undefined : data)
  } catch {
    res.writeHead(500).end('Missing file')
  }
})
server.listen(Number(process.argv[2] ?? 61427), '127.0.0.1', () => {
  console.log('蓝图建造嵌入示例  http://127.0.0.1:' + server.address().port + '/')
})
