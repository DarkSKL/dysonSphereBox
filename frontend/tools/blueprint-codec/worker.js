// 独立版编解码器。脚本和 WASM 从本机站点或包内 Blob 获取，文档只在页面与本 Worker 之间传递。
if (!self.Go) importScripts('./wasm_exec.js')
let ready
async function initialize(wasm) {
  const go = new Go()
  const packed = wasm && self.unpackBuilder
  if (packed) wasm = await self.unpackBuilder(wasm, self.builderWasmSize)
  const compact = self.location.search === '?compact' || (!!wasm && !packed)
  // file:// 页面和它创建的 Worker 没有可共享的 HTTP 源。直接接收压缩字节，不跨来源读取对象地址。
  const response = wasm ? new Response(wasm) : await fetch(compact ? './codec.wasm.gz' : './codec.wasm')
  if (!response.ok) throw Error('本地编解码器启动失败，请检查 Go 工具链')
  // 已由离线解包器或 HTTP Content-Encoding 解压的字节直接使用。普通静态站点和兼容版按 gzip 解压。
  const compressed = compact && !response.headers.get('Content-Encoding')?.includes('gzip')
  const stream = compressed ? response.body.pipeThrough(new DecompressionStream('gzip')) : response.body
  const binary = new Response(stream, {headers: {'Content-Type': 'application/wasm'}})
  const loaded = await WebAssembly.instantiateStreaming(binary, go.importObject)
  void go.run(loaded.instance)
}
self.onmessage = async ({data: {id, op, payload, wasm}}) => {
  try {
    await (ready ??= initialize(wasm))
    self.postMessage({id, ...self.convertLocalBlueprint(op, payload)})
  } catch (e) {
    self.postMessage({id, error: String(e)})
  }
}
