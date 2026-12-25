import {readonly, shallowRef} from 'vue'
import {encyclopediaAchievements} from '../../data/encyclopedia/achievements'
import {loadAllCatalog, loadLocalIconPack, resolveCatalogEntry} from '../../pages/services/encyclopedia/catalog'
import {buildSearchIndex, normalizeKeyword, type EncyclopediaSearchRow} from '../../pages/services/encyclopedia/catalog-core'
import type {EncyclopediaAchievement, EncyclopediaEntry, EncyclopediaKey} from '../../types/encyclopedia'
import type {ForumCodexKind} from '../../types/forum'

// =============== 帖子图鉴检索 ===============
// 所有编辑器共享离线索引与加载任务，阅读详情直接查同一图鉴实体缓存。
export type ForumCodexHit =
  | {kind: EncyclopediaEntry['kind']; id: string; label: string; entry: EncyclopediaEntry}
  | {kind: 'achievement'; id: string; label: string; achievement: EncyclopediaAchievement}

interface SearchRow {
  hit: ForumCodexHit
  names: string[]
  aliases: string[]
  id: string
  extra: string
}

const achievements = new Map(encyclopediaAchievements.map(entry => [String(entry.id), entry]))
const loading = shallowRef(false)
const ready = shallowRef(false)
const collator = new Intl.Collator('zh-CN', {numeric: true})
let pending: Promise<void> | undefined
let index: SearchRow[] = []

function catalogRow({entry, names, aliases, id}: EncyclopediaSearchRow): SearchRow {
  return {
    hit: {kind: entry.kind, id: entry.id, label: entry.name.zh, entry},
    names, aliases, id, extra: entry.gameId?.toString() ?? '',
  }
}

async function load(): Promise<void> {
  if (ready.value) return
  if (!pending) {
    loading.value = true
    pending = Promise.all([loadAllCatalog(), loadLocalIconPack()]).then(([entries]) => {
      const catalogRows = buildSearchIndex(entries).map(catalogRow)
      const achievementRows: SearchRow[] = [...achievements].map(([id, achievement]) => ({
        hit: {kind: 'achievement', id, label: achievement.name, achievement},
        id,
        names: [normalizeKeyword(achievement.name)],
        aliases: [],
        extra: normalizeKeyword(achievement.condition),
      }))
      index = [...catalogRows, ...achievementRows].sort((a, b) => collator.compare(a.hit.label, b.hit.label))
      ready.value = true
    }).finally(() => {
      pending = undefined
      loading.value = false
    })
  }
  await pending
}

function score(row: SearchRow, words: string[], query: string): number {
  if (!query) return 1
  if (row.id === query || row.extra === query || row.names.includes(query)) return 100
  if (row.names.some(name => name.startsWith(query))) return 80
  if (row.aliases.includes(query)) return 60
  const fields = [row.id, ...row.names, ...row.aliases]
  if (words.every(word => fields.some(field => field.includes(word)))) return 40
  return words.every(word => fields.some(field => field.includes(word)) || row.extra.includes(word)) ? 10 : 0
}

/** 先等待 load，再同步匹配名称、别名、编号与成就达成条件。 */
function search(keyword: string, kind?: ForumCodexKind, limit = 40): ForumCodexHit[] {
  const query = normalizeKeyword(keyword)
  const words = query.split(' ')
  const matches: {hit: ForumCodexHit; weight: number}[] = []
  for (const row of index) {
    if (kind && row.hit.kind !== kind) continue
    const weight = score(row, words, query)
    if (weight) matches.push({hit: row.hit, weight})
  }
  return matches.sort((a, b) => b.weight - a.weight).slice(0, Math.max(0, limit)).map(row => row.hit)
}

/** 解析已知种类与编号，未知编号由调用方展示原始标签。 */
async function resolve(kind: ForumCodexKind, id: string): Promise<ForumCodexHit | undefined> {
  if (kind === 'achievement') {
    const achievement = achievements.get(id)
    return achievement && {kind, id, label: achievement.name, achievement}
  }
  await load()
  const entry = resolveCatalogEntry((kind + ':' + id) as EncyclopediaKey)
  return entry && {kind, id, label: entry.name.zh, entry}
}

export function useForumCodex() {
  return {loading: readonly(loading), ready: readonly(ready), load, search, resolve}
}
