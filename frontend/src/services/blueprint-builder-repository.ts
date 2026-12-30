import {readDraft} from '../packages/blueprint-builder/draft'
import type {Draft, Settings} from '../packages/blueprint-builder/types'

// =============== 独立蓝图工程库 ===============
// 仅存本机。轻量目录和完整快照在同一个读写事务里提交，列出工程时不反序列化全部建筑。
export interface Snapshot {
  key: string
  name: string
  updated: number
  count: number
  recovered?: boolean
}
const prefsKey = 'dsbox-blueprint-builder-settings/v2'
const favoriteKey = 'dsbox-builder-favorites/v1'
const fallback = createSessionRepository()
let idbDisabled = false
const IDB_OPEN_TIMEOUT_MS = 1500

const connect = (): Promise<IDBDatabase> =>
  new Promise((resolve, reject) => {
    if (idbDisabled || typeof indexedDB === 'undefined') {
      reject(Error('当前环境不支持 IndexedDB'))
      return
    }
    let settled = false
    const timer = window.setTimeout(() => {
      if (settled) return
      settled = true
      idbDisabled = true
      reject(Error('IndexedDB 打开超时'))
    }, IDB_OPEN_TIMEOUT_MS)
    let req: IDBOpenDBRequest
    try {
      req = indexedDB.open('dsbox-blueprint-builder-v2', 1)
    } catch (error) {
      window.clearTimeout(timer)
      idbDisabled = true
      reject(error instanceof Error ? error : Error(String(error)))
      return
    }
    req.onupgradeneeded = () => {
      if (!req.result.objectStoreNames.contains('drafts')) req.result.createObjectStore('drafts')
      if (!req.result.objectStoreNames.contains('summaries')) req.result.createObjectStore('summaries')
    }
    req.onblocked = () => {
      if (settled) return
      settled = true
      window.clearTimeout(timer)
      idbDisabled = true
      reject(Error('IndexedDB 存储被占用'))
    }
    req.onerror = () => {
      if (settled) return
      settled = true
      window.clearTimeout(timer)
      idbDisabled = true
      reject(req.error ?? Error('无法打开工程存储'))
    }
    req.onsuccess = () => {
      if (settled) {
        req.result.close()
        return
      }
      settled = true
      window.clearTimeout(timer)
      resolve(req.result)
    }
  })

// 嵌入时每个工作区独占一个会话。普通窗口在无法访问 IndexedDB 时共用页面内的后备存储。
export function createSessionRepository() {
  const memoryDrafts = new Map<string, Draft>()
  const memorySummaries = new Map<string, Snapshot>()

  async function save(draft: Draft, manual = false): Promise<boolean> {
    const previous = memorySummaries.get('autosave')
    draft.updated = Math.max(draft.updated, (previous?.updated ?? 0) + 1)
    const summary: Snapshot = {
      key: 'autosave',
      name: draft.name,
      updated: draft.updated,
      count: draft.entities.length,
    }
    if (manual) {
      const key = 'draft-' + draft.updated
      memorySummaries.set(key, {...summary, key})
      memoryDrafts.set(key, draft)
    }
    memorySummaries.set(summary.key, summary)
    memoryDrafts.set(summary.key, draft)
    return false
  }

  return {
    save,
    async list() {
      return [...memorySummaries.values()].sort((a, b) => b.updated - a.updated)
    },
    async load(key = 'autosave') {
      const raw = memoryDrafts.get(key)
      return raw ? readDraft(raw) : null
    },
    async remove(key: string) {
      if (key === 'autosave') throw Error('当前自动存档不能删除')
      memorySummaries.delete(key)
      memoryDrafts.delete(key)
    },
  }
}

async function access<T>(op: (t: IDBTransaction) => IDBRequest<T>, mode: IDBTransactionMode = 'readonly'): Promise<T> {
  const db = await connect()
  try {
    return await new Promise<T>((resolve, reject) => {
      const t = db.transaction(['drafts', 'summaries'], mode)
      const request = op(t)
      t.oncomplete = () => resolve(request.result)
      t.onabort = () => reject(t.error ?? Error('工程存储中断'))
    })
  } finally {
    db.close()
  }
}
export const builderRepository = {
  async save(draft: Draft, manual = false, expected?: number): Promise<boolean> {
    if (idbDisabled || typeof indexedDB === 'undefined') return fallback.save(draft, manual)
    // 多标签页共享一个自动恢复点。检查与覆盖必须置于同一个读写事务，否则两个窗口可能同时看见旧版本。
    let recovered = false
    try {
      await access((t) => {
        const summaries = t.objectStore('summaries'),
          drafts = t.objectStore('drafts')
        const request = summaries.get('autosave')
        request.onsuccess = () => {
          const previous: Snapshot | undefined = request.result
          draft.updated = Math.max(draft.updated, (previous?.updated ?? 0) + 1)
          const summary: Snapshot = {
            key: 'autosave',
            name: draft.name,
            updated: draft.updated,
            count: draft.entities.length,
          }
          const write = () => {
            if (manual) {
              const key = 'draft-' + draft.updated
              summaries.add({...summary, key}, key)
              drafts.add(draft, key)
            }
            summaries.put(summary, summary.key)
            drafts.put(draft, summary.key)
          }
          if (!previous || previous.updated === expected) {
            write()
            return
          }
          // 只为尚未手动存档的外部修改建立恢复版本。通常的自动保存不需要反序列化整张旧图。
          const key = 'draft-' + previous.updated
          const version = summaries.get(key)
          version.onsuccess = () => {
            if (version.result) {
              write()
              return
            }
            const old = drafts.get('autosave')
            old.onsuccess = () => {
              if (old.result) {
                summaries.add({...previous, key, recovered: true}, key)
                drafts.add(old.result, key)
                recovered = true
              }
              write()
            }
          }
        }
        return request
      }, 'readwrite')
      return recovered
    } catch (error) {
      if (idbDisabled) return fallback.save(draft, manual)
      throw error
    }
  },
  async list(): Promise<Snapshot[]> {
    if (idbDisabled || typeof indexedDB === 'undefined') {
      return fallback.list()
    }
    try {
      const rows = await access<Snapshot[]>((t) => t.objectStore('summaries').getAll())
      return rows.sort((a, b) => b.updated - a.updated)
    } catch (error) {
      if (idbDisabled) return fallback.list()
      throw error
    }
  },
  async load(key = 'autosave'): Promise<Draft | null> {
    if (idbDisabled || typeof indexedDB === 'undefined') {
      return fallback.load(key)
    }
    try {
      const raw = await access<unknown>((t) => t.objectStore('drafts').get(key))
      return raw ? readDraft(raw) : null
    } catch (error) {
      if (idbDisabled) {
        return fallback.load(key)
      }
      throw error
    }
  },
  async remove(key: string): Promise<void> {
    if (key === 'autosave') throw Error('当前自动存档不能删除')
    if (idbDisabled || typeof indexedDB === 'undefined') {
      return fallback.remove(key)
    }
    try {
      await access((t) => {
        t.objectStore('summaries').delete(key)
        return t.objectStore('drafts').delete(key)
      }, 'readwrite')
    } catch (error) {
      if (idbDisabled) {
        return fallback.remove(key)
      }
      throw error
    }
  },
  favorites(): number[] {
    try {
      const list: unknown = JSON.parse(localStorage.getItem(favoriteKey) || '[]')
      if (Array.isArray(list)) {
        const seen = new Set<number>()
        return list.slice(0, 36).map((n: unknown) => {
          if (typeof n !== 'number' || !Number.isSafeInteger(n) || n <= 0 || seen.has(n)) return 0
          seen.add(n)
          return n
        })
      }
    } catch {
      /* 只在当前窗口管理快捷清单 */
    }
    return []
  },
  storeFavorites(ids: number[]): void {
    localStorage.setItem(favoriteKey, JSON.stringify(ids))
  },
  preferences(defaultsOnly = false): Settings {
    const motion = !globalThis.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    const settings: Settings = {
      pan: 1,
      orbit: 1,
      zoom: 1,
      inverse: false,
      night: true,
      landscape: true,
      clouds: true,
      grid: true,
      power: true,
      stock: true,
      labels: true,
      materials: true,
      animations: motion,
      uiAnimations: motion,
      enhancements: true,
      quality: 'auto',
      tips: true,
      stats: false,
    }
    if (defaultsOnly) return settings
    try {
      const data = JSON.parse(localStorage.getItem(prefsKey) || '{}') as Partial<Settings>
      for (const key of Object.keys(settings) as (keyof Settings)[]) {
        const v = data[key]
        if (typeof v !== typeof settings[key]) continue
        if (typeof v === 'number' && !(v >= 0.2 && v <= 3)) continue
        if (typeof v === 'string' && !['auto', 'fast', 'high'].includes(v)) continue
        Object.assign(settings, {[key]: v})
      }
    } catch {
      /* 禁用存储时仍可在当前窗口编辑 */
    }
    return settings
  },
  storePreferences(settings: Settings): void {
    localStorage.setItem(prefsKey, JSON.stringify(settings))
  },
}
