// 每份档案保存执行时的参数快照，命中按序号分页读取。进度和新增结果在同一事务提交。
import type {SearchHit, SearchPlan} from '../packages/DSP-Seed-Finder/index'

export interface SeedProfile {
  id: string
  name: string
  plan: SearchPlan
  version: string
  concurrency: number
  next: number
  totalHits: number
  updated: number
  cancelled: boolean
}

let database: Promise<IDBDatabase> | undefined
function open(): Promise<IDBDatabase> {
  return database ??= new Promise((resolve, reject) => {
    const request = indexedDB.open('dsbox-seed-profiles', 1)
    request.onupgradeneeded = () => {
      request.result.createObjectStore('profiles', {keyPath: 'id'})
      request.result.createObjectStore('hits')
    }
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })
}

async function read<T>(store: string, range?: IDBKeyRange): Promise<T[]> {
  const db = await open()
  return new Promise((resolve, reject) => {
    const request = db.transaction(store).objectStore(store).getAll(range)
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })
}

export function listProfiles(): Promise<SeedProfile[]> {
  return read('profiles')
}

export const pageSize = 20
export function readHits(id: string, page: number): Promise<SearchHit[]> {
  return read('hits', IDBKeyRange.bound([id, (page - 1) * pageSize], [id, page * pageSize], false, true))
}

// 覆盖档案配置并清空旧命中记录，供修改条件后保存当前档案使用。
export async function replaceProfile(profile: SeedProfile): Promise<void> {
  const db = await open()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['profiles', 'hits'], 'readwrite')
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error ?? Error('档案写入失败'))
    try {
      tx.objectStore('profiles').put(profile)
      tx.objectStore('hits').delete(IDBKeyRange.bound([profile.id, 0], [profile.id, Number.MAX_SAFE_INTEGER]))
    } catch (error) {
      tx.abort()
      reject(error)
    }
  })
}

export async function writeProfile(profile: SeedProfile, added: SearchHit[], remove = false): Promise<void> {
  const db = await open()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['profiles', 'hits'], 'readwrite')
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error ?? Error('档案写入失败'))
    const profiles = tx.objectStore('profiles')
    const hits = tx.objectStore('hits')
    try {
      if (remove) {
        profiles.delete(profile.id)
        hits.delete(IDBKeyRange.bound([profile.id, 0], [profile.id, Number.MAX_SAFE_INTEGER]))
      } else {
        profiles.put(profile)
        const offset = profile.totalHits - added.length
        added.forEach((hit, index) => hits.add(hit, [profile.id, offset + index]))
      }
    } catch (error) {
      tx.abort()
      reject(error)
    }
  })
}
