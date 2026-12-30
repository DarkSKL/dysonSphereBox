// =============== 双击启动的本地页面 ===============
// 所有内容均来自同一份静态构建。网页启动时一次性展开外层压缩，实际模型按需解码，游戏码模块保持压缩到首次使用。
async function unpack(text, source, size, bytes) {
  if (!source) {
    const data = Uint8Array.fromBase64
      ? Uint8Array.fromBase64(text)
      : Uint8Array.from(atob(text), (c) => c.charCodeAt(0))
    if (data.byteLength !== bytes) throw Error('离线包长度不符')
    const stream = new Blob([data]).stream().pipeThrough(new DecompressionStream('gzip'))
    return new Response(stream).arrayBuffer()
  }
  const url = URL.createObjectURL(new Blob([source], {type: 'text/javascript'}))
  const worker = new Worker(url)
  try {
    return await new Promise((resolve, reject) => {
      worker.onmessage = ({data}) => (data.error ? reject(Error(data.error)) : resolve(data.buffer))
      worker.onerror = () => reject(Error('离线解包器无法启动'))
      worker.postMessage({text, bytes, size})
    })
  } finally {
    worker.terminate()
    URL.revokeObjectURL(url)
  }
}

async function startBuilder() {
  const packed = document.querySelector('#package')
  const text = packed.textContent
  const decoder = document.querySelector('#decoder')
  const source = decoder.textContent
  const wasmSize = Number(decoder.dataset.wasm)
  const size = Number(packed.dataset.size)
  packed.remove()
  decoder.remove()
  const unpacked = await unpack(text, source, size, Number(packed.dataset.bytes))
  if (unpacked.byteLength !== size) throw Error('离线包长度不符')
  const length = new DataView(unpacked).getUint32(0, true)
  const utf8 = new TextDecoder()
  const table = JSON.parse(utf8.decode(new Uint8Array(unpacked, 4, length)))
  let offset = 4 + length
  const urls = Object.create(null)
  const files = Object.create(null)
  const blob = (parts, type = 'text/javascript') => URL.createObjectURL(new Blob(parts, {type}))
  for (const [name, size, type] of table) {
    const bytes = new Uint8Array(unpacked, offset, size)
    if (type) urls[name] = blob([bytes], type)
    else files[name] = bytes
    offset += size
  }
  if (unpacked.byteLength !== offset) throw Error('离线资源不完整')
  // file:// 下部分浏览器无法在 Worker 读取主线程创建的 Blob。只拷贝压缩后的字节，避免保留整个解包缓冲区。
  urls.wasm = files['/_builder_codec/codec.wasm.gz'].slice().buffer
  urls.codec = blob([
    files['/_builder_codec/wasm_exec.js'],
    '\n',
    source,
    '\nself.builderWasmSize = ',
    String(wasmSize),
    ';\n',
    files['/_builder_codec/worker.js'],
  ])
  window.__DSBOX_BUILDER__ = urls
  const style = document.createElement('style')
  style.textContent = utf8.decode(files.style)
  document.head.appendChild(style)
  await import(urls.entry)
}
startBuilder().catch((error) => {
  const errorBox = document.getElementById('builder')
  errorBox.textContent = '蓝图建造未能启动。请用较新的 Chrome 或 Edge 打开，或使用本地预览。' + String(error)
  errorBox.style.cssText = 'padding:28px;color:#eefaff'
})
