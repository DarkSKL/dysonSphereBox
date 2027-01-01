// 文件职责：只读迁移旧版浏览器档案。使用：首次进入观测台时按档案分块导入。
// 边界：不创建数据库，不删除原数据，全部完成后才标记，重试由 Go 按编号去重。
import type {SearchHit} from '../../types/seed'
import {importLegacy} from './seed'

const marker = 'dsbox.seed.sqlite.migrated.v1'
const name = 'dsbox-seed-profiles'
type OldProfile = Record<string, unknown> & {id: string; totalHits: number; plan: Record<string, unknown> & {seeds?: number[]}}
function read<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

async function migrate(db: IDBDatabase, profile: OldProfile): Promise<void> {
  const {seeds: embedded, ...plan} = profile.plan
  const list = db.objectStoreNames.contains('lists')
    ? await read(db.transaction('lists', 'readonly').objectStore('lists').get(profile.id)) as {seeds?: number[]} | undefined
    : undefined
  const seeds = list?.seeds ?? embedded ?? []
  const header = {...profile, plan}
  for (let seedOffset = 0; seedOffset < seeds.length; seedOffset += 32768) {
    const r = await importLegacy({profile: header, seedOffset, seedCount: seeds.length,
      seeds: seeds.slice(seedOffset, seedOffset + 32768), offset: 0, hits: [], final: false})
    if (r.skipped) return
  }
  for (let offset = 0; offset < Math.max(1, profile.totalHits); offset += 1024) {
    const end = Math.min(offset + 1024, profile.totalHits)
    const hits = end > offset ? await read(db.transaction('hits', 'readonly').objectStore('hits').getAll(
      IDBKeyRange.bound([profile.id, offset], [profile.id, end], false, true))) as SearchHit[] : []
    if (hits.length !== end - offset) throw Error('旧档案中的命中记录不完整')
    const r = await importLegacy({profile: header, seedOffset: seeds.length, seedCount: seeds.length,
      offset, hits, final: end === profile.totalHits})
    if (r.skipped) return
  }
}

export async function migrateLegacyProfiles(): Promise<void> {
  if (localStorage.getItem(marker) || !globalThis.indexedDB || typeof indexedDB.databases !== 'function') return
  if ((await indexedDB.databases()).some((entry) => entry.name === name)) {
    const request = indexedDB.open(name)
    request.onupgradeneeded = () => request.transaction?.abort()
    const db = await read(request)
    try {
      const profiles = await read(db.transaction('profiles', 'readonly').objectStore('profiles').getAll()) as OldProfile[]
      const failed: string[] = []
      for (const profile of profiles) {
        try { await migrate(db, profile) }
        catch { failed.push(profile.id) }
      }
      if (failed.length) throw Error(`有 ${failed.length} 份档案尚未迁移`)
    } finally { db.close() }
  }
  localStorage.setItem(marker, '1')
}
