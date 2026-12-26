import type {CSSProperties} from 'vue'
import {encyclopediaAchievementGroups, encyclopediaAchievements} from '../../../data/encyclopedia/achievements'
import {encyclopediaManifest, encyclopediaSpriteReady, resolveCatalogEntry} from '../../../services/encyclopedia/catalog'
import {encyclopediaKindLabels} from '../../../services/encyclopedia/categories'
import type {EncyclopediaAchievement, EncyclopediaEntry, EncyclopediaKey} from '../../../types/encyclopedia'
import type {ForumCodexKind} from '../../../types/forum'

// =============== 论坛图鉴展示元数据与图标样式辅助 ===============
// 说明：统一维护 6 类游戏图鉴（建筑/物品/配方/科技/资源/成就）的标签、Tab 分组、成就查找与精灵图样式计算，
//       供正文渲染器、编辑器原子节点、图鉴插入弹窗与成就详情弹窗共同复用，避免重复定义或与本地离线数据脱节。
// 边界：不自行发起网络请求；精灵图定位完全复用 encyclopediaManifest.sprite 参数。

export interface ForumCodexTabItem {
  readonly key: 'all' | ForumCodexKind
  readonly label: string
}

export const FORUM_CODEX_TABS: readonly ForumCodexTabItem[] = [
  {key: 'all', label: '全部'},
  {key: 'building', label: '建筑'},
  {key: 'item', label: '物品'},
  {key: 'recipe', label: '配方'},
  {key: 'technology', label: '科技'},
  {key: 'resource', label: '资源'},
  {key: 'achievement', label: '成就'},
] as const

export const FORUM_CODEX_KIND_LABELS: Record<ForumCodexKind, string> = {
  ...encyclopediaKindLabels,
  achievement: '成就',
}

export const FORUM_ACHIEVEMENT_GROUP_MAP: ReadonlyMap<string, string> = new Map(
  encyclopediaAchievementGroups.map((item) => [item.key, item.label]),
)

const achievementById = new Map<string, EncyclopediaAchievement>(
  encyclopediaAchievements.map((item) => [String(item.id), item]),
)

/** 按成就编号查找离线成就条目。 */
export function findForumAchievement(id: string): EncyclopediaAchievement | undefined {
  return achievementById.get(String(id))
}

/** 获取成就分组的中文展示名。 */
export function getForumAchievementGroupLabel(group: string): string {
  return FORUM_ACHIEVEMENT_GROUP_MAP.get(group) ?? group
}

/** 同步解析 5 类图鉴实体（需先由 useForumCodex().load() 完成分片加载）。 */
export function resolveForumCodexEntrySync(kind: ForumCodexKind, id: string): EncyclopediaEntry | undefined {
  if (kind === 'achievement') return undefined
  return resolveCatalogEntry(`${kind}:${id}` as EncyclopediaKey)
}

/** 计算与 EntryIcon 完全一致的精灵图内联样式；精灵未就绪或无坐标时返回 null。 */
export function buildCodexSpriteStyle(entry: EncyclopediaEntry | undefined, size: number): {
  readonly monochrome: boolean
  readonly style: CSSProperties
} | null {
  if (!encyclopediaSpriteReady.value || !entry?.icon) return null
  const ratio = size / encyclopediaManifest.sprite.cell
  const image = `url("${encyclopediaManifest.sprite.path}")`
  const bgSize = `${encyclopediaManifest.sprite.width * ratio}px ${encyclopediaManifest.sprite.height * ratio}px`
  const bgPos = `${-entry.icon.x * ratio}px ${-entry.icon.y * ratio}px`
  const monochrome = entry.kind === 'technology'
  if (monochrome) {
    return {
      monochrome: true,
      style: {
        width: `${size}px`,
        height: `${size}px`,
        maskImage: image,
        WebkitMaskImage: image,
        maskSize: bgSize,
        WebkitMaskSize: bgSize,
        maskPosition: bgPos,
        WebkitMaskPosition: bgPos,
      },
    }
  }
  return {
    monochrome: false,
    style: {
      width: `${size}px`,
      height: `${size}px`,
      backgroundImage: image,
      backgroundSize: bgSize,
      backgroundPosition: bgPos,
    },
  }
}
