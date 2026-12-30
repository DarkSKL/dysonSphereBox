import {decodePrintable} from './printable.mjs'
import {ZSTDDecoder} from 'three/examples/jsm/libs/zstddec.module.js'

// =============== 离线资源解压 ===============
// 复用 Three 自带的解码器。启动时的短生命周期 Worker 和首次使用游戏码的 Worker 各解压一次。
// 尺寸来自构建时写入的清单，不使用未知压缩帧提供的长度申请内存。
self.unpackBuilder = async (buffer, size) => {
  if (!Number.isSafeInteger(size) || size <= 0 || size > 64 * 1024 * 1024) throw Error('离线资源长度无效')
  const decoder = new ZSTDDecoder()
  await decoder.init()
  const unpacked = decoder.decode(new Uint8Array(buffer), size)
  if (unpacked.byteLength !== size) throw Error('离线资源不完整')
  return unpacked.buffer
}
self.onmessage = async ({data}) => {
  try {
    const packed = decodePrintable(data.text, data.bytes)
    const buffer = await self.unpackBuilder(packed.buffer, data.size)
    self.postMessage({buffer}, [buffer])
  } catch (error) {
    self.postMessage({error: String(error)})
  }
}
