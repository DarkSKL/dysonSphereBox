import type {Draft} from './types'

// =============== 大工程文件 ===============
// 普通工程保存为可读 JSON。大工程自动压缩，解压逐块检查体积；避免导出的文件超出自身导入能力。
const limit = 256 * 1024 * 1024
const threshold = 32 * 1024 * 1024
const tooBig = () => Error('工程展开后超过 256 MiB，请缩小工程或导出建筑选区')
export async function projectBlob(draft: Draft, compressAt = threshold): Promise<Blob> {
  const json = new Blob([JSON.stringify(draft)], {type: 'application/json'})
  if (json.size > limit) throw tooBig()
  if (json.size < compressAt || typeof CompressionStream === 'undefined') return json
  const stream = json.stream().pipeThrough(new CompressionStream('gzip'))
  const bytes = await new Response(stream).blob()
  return bytes.slice(0, bytes.size, 'application/gzip')
}
export async function projectText(file: Blob): Promise<string> {
  if (file.size > limit) throw tooBig()
  const signature = new Uint8Array(await file.slice(0, 2).arrayBuffer())
  if (signature[0] !== 31 || signature[1] !== 139) return file.text()
  if (typeof DecompressionStream === 'undefined') throw Error('当前浏览器不支持解压缩，请先解压为 JSON 文件')
  const reader = file.stream().pipeThrough(new DecompressionStream('gzip')).getReader()
  const decoder = new TextDecoder('utf-8', {fatal: true})
  let total = 0
  const parts: string[] = []
  try {
    for (;;) {
      const {done, value} = await reader.read()
      if (done) break
      total += value.length
      if (total > limit) {
        await reader.cancel()
        throw tooBig()
      }
      parts.push(decoder.decode(value, {stream: true}))
    }
    parts.push(decoder.decode())
    return parts.join('')
  } finally {
    reader.releaseLock()
  }
}
