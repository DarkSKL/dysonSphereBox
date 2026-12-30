import type {blueprint} from '../../../../wailsjs/go/models'
import {embeddedAssets} from '../../../packages/blueprint-builder/resource'
import type {GameData} from '../../../packages/blueprint-builder/types'

// =============== 建造页的蓝图编解码 ===============
// 桌面端复用量化服务。独立开发预览在 Worker 加载编译自同一个 Go 包的 WASM，内容完全在本地处理。
const desktop = (): boolean => !!(window as Window & {go?: {factory?: {Service?: unknown}}}).go?.factory?.Service
interface Result {
  id: number
  value?: string
  error?: string
}
interface Pending {
  resolve: (s: string) => void
  reject: (e: Error) => void
  timer: number
}
export class BuilderCodec {
  get native(): boolean {
    return desktop()
  }
  async saveCode(name: string, code: string): Promise<string> {
    if (import.meta.env.MODE === 'builder-preview') throw Error('独立预览请下载蓝图文件')
    return (await import('./factory')).exportFactoryBlueprint(name, code)
  }
  private worker?: Worker
  private task = 0
  private waiting = new Map<number, Pending>()
  async decode(code: string): Promise<blueprint.Document> {
    if (!code.trim().startsWith('BLUEPRINT:')) throw Error('请粘贴以 BLUEPRINT: 开头的游戏蓝图')
    if (code.length > 8 * 1024 * 1024) throw Error('蓝图文本超过 8 MiB')
    if (import.meta.env.MODE !== 'builder-preview' && desktop())
      return (await import('./factory')).decodeFactoryBlueprint(code.trim())
    return JSON.parse(await this.convert('decode', code.trim())) as blueprint.Document
  }
  async encode(document: GameData): Promise<string> {
    if (import.meta.env.MODE !== 'builder-preview' && desktop()) {
      const [{blueprint}, {encodeFactoryBlueprint}] = await Promise.all([
        import('../../../../wailsjs/go/models'),
        import('./factory'),
      ])
      return encodeFactoryBlueprint(new blueprint.Document(document))
    }
    return this.convert('encode', JSON.stringify(document))
  }
  private convert(op: 'encode' | 'decode', payload: string): Promise<string> {
    if (!import.meta.env.DEV && import.meta.env.MODE !== 'builder-preview')
      throw Error('请在戴森球盒子桌面端使用游戏码')
    const wasm = this.worker ? undefined : embeddedAssets?.wasm
    if (!this.worker) {
      const worker = (this.worker = new Worker(
        embeddedAssets?.codec ??
          (import.meta.env.MODE === 'builder-preview'
            ? '/_builder_codec/worker.js?compact'
            : '/_builder_codec/worker.js'),
      ))
      worker.onmessage = ({data}: MessageEvent<Result>) => {
        const item = this.waiting.get(data.id)
        if (!item) return
        this.waiting.delete(data.id)
        window.clearTimeout(item.timer)
        if (data.error || !data.value) item.reject(Error(data.error || '蓝图为空'))
        else item.resolve(data.value)
      }
      worker.onerror = () => this.dispose('无法启动本机蓝图编解码器')
    }
    const id = ++this.task
    return new Promise((resolve, reject) => {
      const timer = window.setTimeout(() => this.dispose('处理超时，可以缩小选区或重试'), 90000)
      this.waiting.set(id, {resolve, reject, timer})
      this.worker?.postMessage({op, id, payload, wasm})
    })
  }
  dispose(message = '已取消蓝图操作'): void {
    this.worker?.terminate()
    this.worker = undefined
    for (const {reject, timer} of this.waiting.values()) {
      window.clearTimeout(timer)
      reject(Error(message))
    }
    this.waiting.clear()
  }
}
