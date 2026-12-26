import {nextTick, type Ref} from 'vue'

// =============== 资源选择器键盘导航 ===============
// 说明：等列表更新后再读取当前弹窗的视口，只滚动本次选中的行。
export function scrollRowIntoView(listViewportRef: Ref<HTMLElement | null>, id: string): void {
  void nextTick(() => {
    const host = listViewportRef.value
    if (!host) return
    const target = host.querySelector<HTMLElement>(`[data-row-id="${CSS.escape(id)}"]`)
    target?.scrollIntoView({block: 'nearest'})
  })
}

// =============== 资源选择器路径与时间格式化 ===============
// 说明：拼接托管资源库根目录与相对路径，保持与操作系统原生分隔符一致；同时提供绝对路径判断、路径归一化与紧凑时间文案。
// 边界：纯字符串与日期计算，不访问文件系统；不得对各路径段执行 trim，避免破坏目录或文件名合法前导空格。
export function isAbsoluteNativePath(rawPath: string | undefined): boolean {
  const trimmed = (rawPath || '').trim()
  if (!trimmed) return false
  return /^[A-Za-z]:[\\/]/.test(trimmed) || trimmed.startsWith('\\\\') || trimmed.startsWith('/')
}

export function joinNativePath(root: string, ...segments: string[]): string {
  const trimmedRoot = (root || '').trim()
  if (!trimmedRoot) return ''
  const sep = trimmedRoot.includes('\\') ? '\\' : '/'
  const cleanRoot = trimmedRoot.replace(/[\\/]+$/, '')
  const normalizedParts = segments
    .flatMap((seg) => (seg || '').split(/[\\/]+/))
    .filter((part) => part.length > 0 && part !== '.')
  if (!normalizedParts.length) return cleanRoot
  return `${cleanRoot}${sep}${normalizedParts.join(sep)}`
}

// 说明：蓝图与存档面板共用上级目录提示，根目录文件不显示目录名。
export function resolveParentFolderHint(relativePath: string): string {
  const clean = (relativePath || '').replace(/\\/g, '/')
  const lastSlash = clean.lastIndexOf('/')
  if (lastSlash <= 0) return ''
  return clean.slice(0, lastSlash)
}

// 说明：将本地路径转为统一小写正斜杠形式，仅用于选中态回显比对。
export function normalizePathForCompare(rawPath: string | undefined): string {
  return (rawPath || '').trim().replace(/\\/g, '/').replace(/\/+$/, '').toLowerCase()
}

// 说明：将时间字符串格式化为卡片底部使用的紧凑月日（MM/DD）；可选附带时分（MM/DD HH:mm）。
export function formatCompactDate(value: string | undefined, withTime = false): string {
  if (!value) return '--'
  const date = new Date(value)
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return '--'
  const pad = (n: number): string => String(n).padStart(2, '0')
  const base = `${pad(date.getMonth() + 1)}/${pad(date.getDate())}`
  if (!withTime) return base
  return `${base} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

// 说明：将时间字符串格式化为详情摘要栏使用的完整日期时间（YYYY/MM/DD HH:mm）。
export function formatCompactDateTime(value: string | undefined): string {
  if (!value) return '未知时间'
  const date = new Date(value)
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return '未知时间'
  const pad = (n: number): string => String(n).padStart(2, '0')
  return `${date.getFullYear()}/${pad(date.getMonth() + 1)}/${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}
