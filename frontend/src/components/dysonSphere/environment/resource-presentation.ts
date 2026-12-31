import type {contract, environment} from '../../../../wailsjs/go/models'
import {isBackedUpPackage, localBackupHint} from '../../../services/dysonSphere/mod/installed-mod-repository'
import {canRecoverMissingModMirror, missingModMirrorHint} from '../../../composables/dysonSphere/useEnvironmentContextMenu'
import type {ResourceCardTone} from '../../../types/environment'
import type {ResourceCardBadge} from './resource-card.vue'
import {
  FORUM_EMOJI_KEY_PATTERN,
  FORUM_EMOJI_UNKNOWN_FALLBACK,
  getForumEmojiByKey,
} from '../../../utils/forum/forum-emojis'

// =============== 卡片状态 ===============
// 说明：把后端状态映射为卡片色调和状态文案。
const stateLabels: Record<string, string> = {
  enabled: '已启用',
  disabled: '已禁用',
  conflict: '冲突',
  missing: '不可用',
}
export const stateLabel = (state: string): string => stateLabels[state] || '未启用'

export const stateTone = (state: string): ResourceCardTone => {
  if (state === 'enabled' || state === 'disabled' || state === 'missing' || state === 'conflict') {
    return state
  }
  return 'default'
}

export const modTone = (mod: environment.EnvironmentModItem): ResourceCardTone => {
  if (isBackedUpPackage(mod)) return 'disabled'
  if (mod.state === 'missing' || mod.state === 'conflict') return mod.state
  if (!mod.supported) {
    return 'unsupported'
  }
  return mod.installerManaged ? 'market' : stateTone(mod.state)
}
export const modStatus = (mod: environment.EnvironmentModItem): string => {
  if (isBackedUpPackage(mod)) return '已备份'
  if (canRecoverMissingModMirror(mod)) return '待恢复'
  if (mod.state === 'missing' || mod.state === 'conflict') return stateLabel(mod.state)
  if (!mod.supported) {
    return '不支持'
  }
  return mod.installerManaged ? '可切换' : stateLabel(mod.state)
}

// =============== 资源库模组标题与微标 ===============
// 说明：仅在模组含多模组合集或非默认落位桶（patchers/monomod/core/config）时在卡片右上角展示极轻 4px 微标；
// 边界：这里只解释当前快照，不做依赖检查和游戏目录操作。
const MOD_EXTRA_BUCKETS = ['patchers', 'monomod', 'core', 'config'] as const

export const modCardBadges = (mod: environment.EnvironmentModItem): ResourceCardBadge[] => {
  const pkg = mod.modPackage
  if (!pkg) return []
  const badges: ResourceCardBadge[] = []
  if (pkg.isMultiMod) {
    badges.push({label: '合集', tone: 'brand'})
  }
  const bucketSet = new Set(pkg.buckets ?? [])
  for (const [key, count] of Object.entries(pkg.bucketCounts ?? {})) {
    if (count > 0) bucketSet.add(key)
  }
  for (const bucket of MOD_EXTRA_BUCKETS) {
    if (!bucketSet.has(bucket)) continue
    badges.push({label: bucket, tone: bucket === 'config' ? 'warn' : 'info'})
  }
  return badges
}

// 说明：将资源市场卡片简介中的 [[emoji:<pack>:<id>]] 短码转换为纯文本标签，供卡片原生 title / aria-label 安全展示。
// 边界：已收录表情转 [<label>]，未收录回退 FORUM_EMOJI_UNKNOWN_FALLBACK，避免悬停气泡露出原始短码。
const MOD_DESCRIPTION_EMOJI_PATTERN = new RegExp(
  '\\[\\[emoji:(' + FORUM_EMOJI_KEY_PATTERN.source.slice(1, -1) + ')\\]\\]',
  'g',
)

const formatPlainModDescription = (raw?: string): string => {
  if (!raw) return ''
  return raw.replace(MOD_DESCRIPTION_EMOJI_PATTERN, (_match, key: string) => {
    const emoji = getForumEmojiByKey(key)
    return emoji ? `[${emoji.label}]` : FORUM_EMOJI_UNKNOWN_FALLBACK
  })
}

export const modCardTitle = (mod: environment.EnvironmentModItem): string => {
  if (isBackedUpPackage(mod)) return localBackupHint
  if (canRecoverMissingModMirror(mod)) return `客户端镜像已丢失。点击从原游戏目录恢复。${missingModMirrorHint}`
  if (mod.state === 'missing' || mod.state === 'conflict') {
    return [mod.warning, '点击查看同步修复和禁用选项。'].filter(Boolean).join('\n')
  }
  const base = mod.installerManaged && mod.supported
    ? '当前由模组市场管理。点击可确认备份并切换到本机资源。'
    : mod.warning || formatPlainModDescription(mod.description).trim() || mod.name
  const pkg = mod.modPackage
  if (!pkg) return base
  const tags: string[] = []
  if (pkg.isMultiMod) tags.push(`多模组合集 (${pkg.subModCount || 0} 项)`)
  if (pkg.buckets?.length) tags.push(`落位: ${pkg.buckets.join(', ')}`)
  return tags.length > 0 ? `${base}\n${tags.join(' · ')}` : base
}

// =============== 市场包与托管资源展示 ===============
// 说明：卡片和详情共用标题回退顺序；机甲与球壳日期使用本地月日，空值或非法时间留空。
export const packTitle = (pack: contract.InstalledPackageSummary): string => pack.displayName || pack.name || pack.packageKey

export const formatCompactAssetDate = (raw?: string): string => {
  if (!raw) return ''
  const parsed = new Date(raw)
  if (Number.isNaN(parsed.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())}`
}
