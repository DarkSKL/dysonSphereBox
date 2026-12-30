import type {BuilderCodec} from '../pages/services/dysonSphere/builder-codec'

// =============== 蓝图建造 · 单个游戏文件 ===============
// 桌面端只拿到本次原生保存框的会话标识。独立版只使用本页获得的句柄，不上传、不持久化授权。
export interface BlueprintFile {
  readonly path: string
  original: string
  write: (code: string, current: () => boolean) => Promise<void>
  close: () => Promise<void>
}

type PickerWindow = Window & {
  showSaveFilePicker?: (options: {
    id: string
    suggestedName: string
    excludeAcceptAllOption: boolean
    types: {description: string; accept: Record<string, string[]>}[]
  }) => Promise<FileSystemFileHandle>
}

export function fileSyncMode(codec: BuilderCodec): 'desktop' | 'browser' | 'download' {
  if (import.meta.env.MODE !== 'builder-preview' && codec.native) return 'desktop'
  return typeof (window as PickerWindow).showSaveFilePicker === 'function' ? 'browser' : 'download'
}

export function gameFileName(name: string): string {
  return (
    (name
      .trim()
      .replace(/\.txt$/i, '')
      .replace(/[\\/:*?"<>|\u0000-\u001f]/g, '_')
      .replace(/[. ]+$/g, '') || '蓝图') + '.txt'
  )
}

async function readTarget(file: File): Promise<string> {
  if (file.size > 8 * 1024 * 1024) throw Error('所选文件超过 8 MiB，请选择新的蓝图文件')
  // 保留 BOM、换行等原始差异。非 UTF-8 的旧文件不得被当成空文件写入。
  return new TextDecoder('utf-8', {fatal: true, ignoreBOM: true}).decode(await file.arrayBuffer())
}

async function browserTarget(handle: FileSystemFileHandle, codec: BuilderCodec): Promise<BlueprintFile> {
  if (!/\.txt$/i.test(handle.name)) throw Error('请选择 .txt 蓝图文件')
  const first = await handle.getFile()
  let expected = await readTarget(first)
  let modified = first.lastModified
  if (expected.length) {
    try {
      await codec.decode(expected.trim())
    } catch {
      throw Error('目标不是可读取的游戏蓝图，请另选一个 .txt 文件')
    }
  }
  const conflict = '文件已被外部修改，已暂停写入。请核对后重新选择文件'
  const check = async () => {
    const file = await handle.getFile()
    if (file.lastModified !== modified || (await readTarget(file)) !== expected) throw Error(conflict)
  }
  return {
    path: handle.name,
    original: expected.trim(),
    async write(code, current) {
      if (!current()) return
      await check()
      if (!current() || expected === code) return
      // 支持独占写的浏览器禁止两个窗口同时提交，其他实现仍在关闭临时流之前复核磁盘原文。
      const options = {keepExistingData: false, mode: 'exclusive'}
      const output = await handle.createWritable(options)
      let closed = false
      try {
        if (!current()) return
        await output.write(code)
        await check()
        if (!current()) return
        await output.close()
        closed = true
        const written = await handle.getFile()
        if ((await readTarget(written)) !== code) throw Error(conflict)
        expected = code
        modified = written.lastModified
      } finally {
        if (!closed) await output.abort().catch(() => undefined)
      }
    },
    close: async () => {},
  }
}

/** 必须从点击事件直接进入选择器，浏览器的临时用户激活不能跨过异步编码。 */
export async function selectBlueprintFile(name: string, codec: BuilderCodec): Promise<BlueprintFile | undefined> {
  if (import.meta.env.MODE !== 'builder-preview' && codec.native) {
    const service = await import('../../wailsjs/go/factory/Service')
    const target = await service.SelectBlueprintSyncFile(name)
    if (!target?.token) return
    const {token} = target
    return {
      path: target.path,
      original: target.original,
      async write(code, current) {
        if (current()) await service.WriteBlueprintSyncFile(token, code)
      },
      close: () => service.CloseBlueprintSyncFile(token),
    }
  }
  const picker = window as PickerWindow
  if (!picker.showSaveFilePicker) throw Error('当前浏览器不支持直接写入文件，请使用桌面版或手动导出')
  const handle = await picker.showSaveFilePicker({
    id: 'dsbox-blueprint',
    suggestedName: gameFileName(name),
    excludeAcceptAllOption: true,
    types: [{description: '游戏蓝图', accept: {'text/plain': ['.txt']}}],
  })
  return browserTarget(handle, codec)
}
