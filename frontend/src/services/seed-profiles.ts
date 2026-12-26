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
    const request = indexedDB.open('dsbox-seed-profiles', 2)
    request.onupgradeneeded = ({oldVersion}) => {
      if (oldVersion === 0) {
        request.result.createObjectStore('profiles', {keyPath: 'id'})
        request.result.createObjectStore('hits')
      }
      request.result.createObjectStore('lists', {keyPath: 'id'})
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

export async function listProfiles(): Promise<SeedProfile[]> {
  const db = await open()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['profiles', 'lists'])
    const profiles = tx.objectStore('profiles').getAll()
    const lists = tx.objectStore('lists').getAll()
    tx.onabort = () => reject(tx.error ?? Error('无法读取搜索档案'))
    tx.oncomplete = () => {
      const seedsByID = new Map<string, readonly number[]>(lists.result.map(({id, seeds}) => [id, seeds]))
      resolve(profiles.result.map((profile: SeedProfile) => {
        const seeds = seedsByID.get(profile.id)
        return seeds ? {...profile, plan: {...profile.plan, seeds}} : profile
      }))
    }
  })
}

export const pageSize = 20
export function readHits(id: string, page: number): Promise<SearchHit[]> {
  return read('hits', IDBKeyRange.bound([id, (page - 1) * pageSize], [id, page * pageSize], false, true))
}

// 分段读取已提交的结果；导出时按点击瞬间的命中总数截取，排除后续命中。
export function readHitRange(id: string, offset: number, end: number): Promise<SearchHit[]> {
  return read('hits', IDBKeyRange.bound([id, offset], [id, end], false, true))
}

function putProfile(tx: IDBTransaction, profile: SeedProfile, storeList: boolean): void {
  // 列表和档案在同一事务提交，但搜索的定时进度写入不重复复制整份列表。
  const {seeds, ...plan} = profile.plan
  tx.objectStore('profiles').put({...profile, plan})
  if (!storeList) return
  const lists = tx.objectStore('lists')
  if (seeds) lists.put({id: profile.id, seeds})
  else lists.delete(profile.id)
}

// 覆盖档案配置并清空旧命中记录，供修改条件后保存当前档案使用。
export async function replaceProfile(profile: SeedProfile): Promise<void> {
  const db = await open()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['profiles', 'hits', 'lists'], 'readwrite')
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error ?? Error('档案写入失败'))
    try {
      putProfile(tx, profile, true)
      tx.objectStore('hits').delete(IDBKeyRange.bound([profile.id, 0], [profile.id, Number.MAX_SAFE_INTEGER]))
    } catch (error) {
      tx.abort()
      reject(error)
    }
  })
}

export async function writeProfile(profile: SeedProfile, added: SearchHit[], remove = false, storeList = false): Promise<void> {
  const db = await open()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(remove || storeList ? ['profiles', 'hits', 'lists'] : ['profiles', 'hits'], 'readwrite')
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error ?? Error('档案写入失败'))
    const profiles = tx.objectStore('profiles')
    const hits = tx.objectStore('hits')
    try {
      if (remove) {
        profiles.delete(profile.id)
        tx.objectStore('lists').delete(profile.id)
        hits.delete(IDBKeyRange.bound([profile.id, 0], [profile.id, Number.MAX_SAFE_INTEGER]))
      } else {
        putProfile(tx, profile, storeList)
        const offset = profile.totalHits - added.length
        added.forEach((hit, index) => hits.add(hit, [profile.id, offset + index]))
      }
    } catch (error) {
      tx.abort()
      reject(error)
    }
  })
}
