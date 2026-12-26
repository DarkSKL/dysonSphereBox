import {computed, onScopeDispose} from 'vue'
import {onCommunityCacheUpdate} from '../../services/community/community-cache-updates'
import fallbackDark from '../../assets/images/community/card-loading-dark.webp?url'
import fallbackLight from '../../assets/images/community/card-loading-light.webp?url'
import {accountSessionKey, resolveAvatarUrl} from '../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../services/system/server'
import {forumRepository} from '../../services/forum/forum-repository'
import type {ForumCoverPresetItem, ForumCoverTheme} from '../../types/forum'
import {useThemeMode} from '../useThemeMode'

// =============== 官方 15 款预选封面内置目录（本地内嵌静态资产 + 服务端目录扩展） ===============
// 说明：与服务端白名单保持 100% 一致，15 款昼/夜共 30 张微浮雕 WebP 已随客户端内嵌在 frontend/public/forum-covers/，
//       离线、本地开发或云端 OSS 尚未同步时均能零延迟渲染；服务端后续若新增目录项则自动经服务器地址加载。
// 边界：本地只映射白名单内置 ID，未知或非法 ID 回退至内置通用压印底图。
const makeBuiltinPreset = (
  group: string,
  groupName: string,
  id: string,
  name: string,
): ForumCoverPresetItem => ({
  id,
  group,
  groupName,
  name,
  lightUrl: `/uploads/file/forum-covers/${id}-light.webp`,
  darkUrl: `/uploads/file/forum-covers/${id}-dark.webp`,
})

export const BUILTIN_FORUM_COVER_PRESETS: readonly ForumCoverPresetItem[] = [
  makeBuiltinPreset('blueprint', '蓝图', 'blueprint-shell', '恒星戴森壳'),
  makeBuiltinPreset('blueprint', '蓝图', 'blueprint-matrix', '矩阵产线'),
  makeBuiltinPreset('blueprint', '蓝图', 'blueprint-grid', '建筑蓝图网格'),
  makeBuiltinPreset('video', '视频', 'video-orbit-frame', '轨道影像帧'),
  makeBuiltinPreset('video', '视频', 'video-film-arc', '星海胶片弧'),
  makeBuiltinPreset('video', '视频', 'video-viewfinder', '观测取景框'),
  makeBuiltinPreset('mod', '模组', 'mod-slot', '模块化插槽'),
  makeBuiltinPreset('mod', '模组', 'mod-gear-core', '双齿轮内核'),
  makeBuiltinPreset('mod', '模组', 'mod-crystal-array', '晶体核心阵列'),
  makeBuiltinPreset('save', '存档', 'save-star-map', '星系总览盘'),
  makeBuiltinPreset('save', '存档', 'save-logistics', '星际物流枢纽'),
  makeBuiltinPreset('save', '存档', 'save-cluster-anchor', '星团坐标锚'),
  makeBuiltinPreset('general', '图文综合', 'general-dyson-ring', '经典戴森环'),
  makeBuiltinPreset('general', '图文综合', 'general-astrolabe', '天体观测罗盘'),
  makeBuiltinPreset('general', '图文综合', 'general-beacon', '深空信标波纹'),
]

const BUILTIN_FORUM_COVER_PRESET_IDS: ReadonlySet<string> = new Set(
  BUILTIN_FORUM_COVER_PRESETS.map((item) => item.id),
)

// =============== 官方预设匹配与地址解析 ===============
// 与服务端按正文出现顺序匹配首个可用资源类型；只有纯文字帖才从分类推断。
export function inferAutoCoverPreset(resourceKinds: readonly string[], categoryCode?: string): string {
  for (const kind of resourceKinds) {
    switch (kind) {
      case 'blueprint': return 'blueprint-shell'
      case 'video': return 'video-orbit-frame'
      case 'mod': return 'mod-slot'
      case 'save': return 'save-star-map'
    }
  }
  switch (categoryCode) {
    case 'creation': return 'blueprint-shell'
    case 'guide': return 'general-astrolabe'
    case 'help': return 'general-beacon'
    default: return 'general-dyson-ring'
  }
}

export function forumCoverFallback(theme: ForumCoverTheme): string {
  return theme === 'light' ? fallbackLight : fallbackDark
}

/** 列表与编辑器按标识取图：内置 15 款优先走客户端本地内嵌静态资产，服务端新增扩展款走当前服务器目录。 */
export function resolveForumCoverPresetUrl(
  presetId: string | undefined,
  theme: ForumCoverTheme,
  serverAddress: string,
  ready: boolean,
): string {
  const variant: ForumCoverTheme = theme === 'light' ? 'light' : 'dark'
  const fallback = forumCoverFallback(variant)
  if (!presetId || !/^[a-z][a-z0-9-]{0,63}$/.test(presetId)) return fallback
  if (BUILTIN_FORUM_COVER_PRESET_IDS.has(presetId)) {
    return `/forum-covers/${presetId}-${variant}.webp`
  }
  if (!ready) return fallback
  return resolveAvatarUrl('/uploads/file/forum-covers/' + presetId + '-' + variant + '.webp', serverAddress, ready) || fallback
}

/** 所有列表与编辑器都随应用主题和服务器切换重新解析预设。 */
export function useForumPresetUrl() {
  const {themeMode} = useThemeMode()
  return (id: string): string => resolveForumCoverPresetUrl(id, themeMode.value, serverEffectiveAddress.value, serverAddressReady.value)
}

/** 编辑器按会话复用目录及并发请求。服务器暂不可用时不影响其他封面操作。 */
export function useForumCoverPresets() {
  const query = forumRepository.coverPresets.use(() => true, () => Boolean(accountSessionKey.value))
  onScopeDispose(onCommunityCacheUpdate(({api}) => {
    if (api === 'forum.coverPresets') void forumRepository.coverPresets.sync(true, {snapshotOnly: true}).catch(() => undefined)
  }))
  const coverPresets = computed<readonly ForumCoverPresetItem[]>(() => (
    query.data.value && query.data.value.length > 0 ? query.data.value : BUILTIN_FORUM_COVER_PRESETS
  ))
  const presetUrl = useForumPresetUrl()
  return {coverPresets, presetUrl, loadingPresets: query.isLoading}
}
