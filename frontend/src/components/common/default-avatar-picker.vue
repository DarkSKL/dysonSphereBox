<script setup lang="ts">
import {Shuffle} from '@lucide/vue'
import {computed, onBeforeUnmount, reactive, ref, watch, type ComponentPublicInstance} from 'vue'
import {
  defaultAvatarUrl,
  resolveAvatarUrl,
  type DefaultAvatarItem,
} from '../../services/system/account'
import {serverAddressReady, serverEffectiveAddress} from '../../services/system/server'

// =============== 组件契约 ===============
// 说明：提供无卡片嵌套的极简官方默认头像选盘，直接贴合表单画布，供注册页与编辑资料页共用；
//       支持列表拉取期 8 格圆形 loading 占位及单图异步加载态，避免表单高度跳动与兜底图闪烁。
// 使用：传入服务端拉取到的 DefaultAvatarItem 列表与当前选中路径（v-model）；列表为空且非加载态时自动隐藏。
// 边界：图片地址统一经 resolveAvatarUrl 解析并带 no-referrer；单图加载失败按条目键局部回退至 defaultAvatarUrl。
export interface DefaultAvatarPickerProps {
  /** 官方默认头像列表；为空且非 loading 时不渲染。 */
  readonly items: readonly DefaultAvatarItem[]
  /** 当前选中的头像路径（支持带或不带前导斜杠比对）。 */
  readonly modelValue: string
  /** 布局变体：register 为注册表单顶部的紧凑单行选盘，edit 为编辑资料页的宽幅单行选盘。 */
  readonly variant: 'register' | 'edit'
  /** 已保存的头像路径（仅 edit 模式用于提示当前已用项）。 */
  readonly savedUrl?: string
  /** 列表拉取中：尚未拿到列表时渲染同高度 8 格圆形 loading 占位，防止表单跳动。 */
  readonly loading?: boolean
  /** 重置代次：弹窗重开或切服递增时自动清除旧失败记录，允许重新加载远端头像。 */
  readonly resetKey?: number
  /** 禁用态（表单提交中或自定义头像上传中）。 */
  readonly disabled?: boolean
}

const props = withDefaults(defineProps<DefaultAvatarPickerProps>(), {
  savedUrl: '',
  loading: false,
  resetKey: 0,
  disabled: false,
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
}>()

const PLACEHOLDER_SLOT_COUNT = 8

// =============== 路径比对与单图加载/失败隔离 ===============
// 说明：服务端历史数据或配置可能存在前导斜杠差异，统一归一化后比对；
//       按 imageKey 独立追踪每张图片的已加载态与失败态，仅真实失败时回退至 defaultAvatarUrl。
const normalizeAvatarPath = (raw?: string): string => (raw ?? '').trim().replace(/^\/+/, '')

const isSameAvatarPath = (left?: string, right?: string): boolean => {
  const a = normalizeAvatarPath(left)
  const b = normalizeAvatarPath(right)
  return Boolean(a && b && a === b)
}

const loadedImageKeys = reactive<Record<string, boolean>>({})
const failedImageKeys = reactive<Record<string, boolean>>({})
const shuffleSpinning = ref(false)
let shuffleSpinTimer: ReturnType<typeof setTimeout> | null = null

const clearFailedImageKeys = (): void => {
  for (const key of Object.keys(failedImageKeys)) {
    delete failedImageKeys[key]
  }
}

// 弹窗重开或切换服务器时重置历史失败记录，避免短暂断网后停留在兜底图。
watch([() => props.resetKey, serverEffectiveAddress], () => {
  clearFailedImageKeys()
})

interface ResolvedAvatarEntry {
  readonly item: DefaultAvatarItem
  readonly imageKey: string
  readonly isRemote: boolean
  readonly isLoading: boolean
  readonly src: string
  readonly selected: boolean
  readonly saved: boolean
  readonly tooltip: string
}

const resolveItemSource = (item: DefaultAvatarItem): {imageKey: string; isRemote: boolean; isLoading: boolean; src: string} => {
  const resolved = resolveAvatarUrl(item.url, serverEffectiveAddress.value, serverAddressReady.value)
  const imageKey = JSON.stringify([
    item.id,
    item.url,
    serverEffectiveAddress.value,
    serverAddressReady.value,
    resolved,
  ])
  const isRemote = Boolean(resolved)
  const isFailed = Boolean(failedImageKeys[imageKey])
  const isLoaded = Boolean(loadedImageKeys[imageKey])
  const isLoading = isRemote && !isLoaded && !isFailed
  const src = isRemote && !isFailed ? resolved : defaultAvatarUrl
  return {imageKey, isRemote, isLoading, src}
}

const resolvedEntries = computed<ResolvedAvatarEntry[]>(() => (
  props.items.map((item) => {
    const {imageKey, isRemote, isLoading, src} = resolveItemSource(item)
    const selected = isSameAvatarPath(item.url, props.modelValue)
    const saved = props.variant === 'edit' && isSameAvatarPath(item.url, props.savedUrl)
    const tooltip = saved ? `${item.name}（当前使用）` : item.name
    return {item, imageKey, isRemote, isLoading, src, selected, saved, tooltip}
  })
))

const isShowingPlaceholders = computed(() => props.loading && resolvedEntries.value.length === 0)
const isVisible = computed(() => resolvedEntries.value.length > 0 || isShowingPlaceholders.value)

const selectedEntry = computed<ResolvedAvatarEntry | null>(() => (
  resolvedEntries.value.find((entry) => entry.selected) ?? null
))

// 挂载或复用时立即检测浏览器内存缓存，命中缓存时跳过 loading 态零闪烁秒出。
const syncCachedImage = (
  el: Element | ComponentPublicInstance | null,
  imageKey: string,
  isRemote: boolean,
): void => {
  if (!isRemote || loadedImageKeys[imageKey] || failedImageKeys[imageKey]) return
  if (el instanceof HTMLImageElement && el.complete && el.naturalWidth > 0) {
    loadedImageKeys[imageKey] = true
  }
}

const handleImageLoad = (imageKey: string, isRemote: boolean): void => {
  if (!isRemote) return
  delete failedImageKeys[imageKey]
  loadedImageKeys[imageKey] = true
}

const handleImageError = (imageKey: string, src: string): void => {
  if (src === defaultAvatarUrl) return
  delete loadedImageKeys[imageKey]
  failedImageKeys[imageKey] = true
}

// =============== 选择与随机切换交互 ===============
// 说明：点击选盘项立即派发对应官方路径；随机切换在多于 1 项时必然切换到与当前不同的一张，并触发轻量图标反馈。
const selectAvatar = (item: DefaultAvatarItem): void => {
  if (props.disabled) return
  emit('update:modelValue', item.url)
}

const pickRandomAvatar = (): void => {
  if (props.disabled || props.items.length === 0) return
  const candidates = props.items.filter((item) => !isSameAvatarPath(item.url, props.modelValue))
  const pool = candidates.length > 0 ? candidates : props.items
  const picked = pool[Math.floor(Math.random() * pool.length)]
  if (picked) emit('update:modelValue', picked.url)
  shuffleSpinning.value = false
  if (shuffleSpinTimer !== null) clearTimeout(shuffleSpinTimer)
  requestAnimationFrame(() => {
    shuffleSpinning.value = true
    shuffleSpinTimer = setTimeout(() => {
      shuffleSpinning.value = false
      shuffleSpinTimer = null
    }, 240)
  })
}

onBeforeUnmount(() => {
  if (shuffleSpinTimer !== null) {
    clearTimeout(shuffleSpinTimer)
    shuffleSpinTimer = null
  }
})
</script>

<template>
  <!-- ~ 官方默认头像无框选盘 -->
  <!-- * 说明：直接融入表单画布的单行 8 枚透明底头像 Dock，支持列表拉取期 8 格圆形 loading 占位与单图异步轨道加载态 -->
  <!-- * 交互：点击任意头像切换，悬停通过 Naive UI Tooltip 展示角色名，右上角无框微操作随机切换不同头像 -->
  <!-- * 依赖：items、modelValue、loading、resetKey、resolveAvatarUrl 与 Naive UI n-tooltip -->
  <!-- * 边界：items 为空且非 loading 时不渲染；单图未解码前保持透明并显示细环 loading，仅真实失败才回退默认图 -->
  <section
    v-if="isVisible"
    class="avatar-dock"
    :class="[`is-${variant}`, {'is-disabled': disabled, 'is-fetching': isShowingPlaceholders}]"
    role="radiogroup"
    :aria-label="variant === 'register' ? '选择默认头像' : '官方默认头像'"
    :aria-busy="isShowingPlaceholders || undefined"
  >
    <div class="avatar-dock-head">
      <div class="avatar-dock-caption">
        <span class="avatar-dock-label">{{ variant === 'register' ? '头像' : '官方预设' }}</span>
        <span
          v-if="isShowingPlaceholders"
          class="avatar-dock-status"
        >
          正在载入预设…
        </span>
        <span
          v-else-if="variant === 'register' && selectedEntry"
          class="avatar-dock-selected-name"
          :title="selectedEntry.item.name"
        >
          {{ selectedEntry.item.name }}
        </span>
      </div>
      <button
        type="button"
        class="avatar-dock-shuffle"
        :class="{'is-nudged': shuffleSpinning}"
        :disabled="disabled || isShowingPlaceholders || resolvedEntries.length <= 1"
        title="随机切换一个不同的默认头像"
        @click="pickRandomAvatar"
      >
        <Shuffle :size="12" :stroke-width="2" aria-hidden="true" />
        <span>随机换一个</span>
      </button>
    </div>

    <!-- 列表尚未返回时渲染同高度 8 格圆形 loading 占位，避免数据回来时表单上下跳动 -->
    <div v-if="isShowingPlaceholders" class="avatar-dock-rail" aria-hidden="true">
      <div v-for="slotIndex in PLACEHOLDER_SLOT_COUNT" :key="slotIndex" class="avatar-dock-slot">
        <span class="avatar-dock-item is-placeholder is-loading">
          <span class="avatar-dock-loader">
            <svg class="avatar-dock-spinner" viewBox="0 0 24 24" fill="none">
              <circle class="avatar-dock-spinner-track" cx="12" cy="12" r="9.5" />
              <path class="avatar-dock-spinner-arc" d="M 12 2.5 A 9.5 9.5 0 0 1 21.5 12" />
            </svg>
          </span>
        </span>
      </div>
    </div>

    <div v-else class="avatar-dock-rail">
      <n-tooltip
        v-for="entry in resolvedEntries"
        :key="entry.item.id"
        :delay="140"
        :z-index="2650"
        placement="top"
      >
        <template #trigger>
          <div class="avatar-dock-slot" :class="{'is-selected': entry.selected, 'is-saved': entry.saved}">
            <button
              type="button"
              role="radio"
              class="avatar-dock-item"
              :class="{'is-selected': entry.selected, 'is-loading': entry.isLoading}"
              :aria-checked="entry.selected"
              :aria-label="entry.tooltip"
              :aria-busy="entry.isLoading || undefined"
              :disabled="disabled"
              @click="selectAvatar(entry.item)"
            >
              <img
                :ref="(el) => syncCachedImage(el, entry.imageKey, entry.isRemote)"
                :key="`${entry.imageKey}:${resetKey}`"
                :src="entry.src"
                :alt="entry.item.name"
                :class="{'is-pending': entry.isLoading}"
                referrerpolicy="no-referrer"
                @load="handleImageLoad(entry.imageKey, entry.isRemote)"
                @error="handleImageError(entry.imageKey, entry.src)"
              />
              <span v-if="entry.isLoading" class="avatar-dock-loader" aria-hidden="true">
                <svg class="avatar-dock-spinner" viewBox="0 0 24 24" fill="none">
                  <circle class="avatar-dock-spinner-track" cx="12" cy="12" r="9.5" />
                  <path class="avatar-dock-spinner-arc" d="M 12 2.5 A 9.5 9.5 0 0 1 21.5 12" />
                </svg>
              </span>
            </button>
            <span class="avatar-dock-indicator" aria-hidden="true" />
          </div>
        </template>
        {{ entry.tooltip }}
      </n-tooltip>
    </div>
  </section>
</template>

<style scoped lang="scss">
// =============== 昼夜透明底哑光圆盘与轨道 Loading Token ===============
// 说明：去重阴影与硬边框，用轻柔哑光圆盘承托真透明底手绘 Q 版头像与极细轨道加载环。
.avatar-dock {
  --dock-ease: cubic-bezier(0.23, 1, 0.32, 1);
  --dock-well-bg: radial-gradient(circle at 50% 36%, #f6f7f9 0%, #e5e7ec 100%);
  --dock-well-ring: rgb(0 0 0 / 0.09);
  --dock-selected-glow: 0 3px 10px rgb(0 0 0 / 0.12);
  --dock-spinner-color: rgb(28 28 30 / 0.52);
  --dock-spinner-glow: none;
  --dock-breathe-sheen: radial-gradient(circle at 50% 34%, rgb(255 255 255 / 0.65), transparent 68%);

  display: grid;
  min-width: 0;
  gap: 9px;
}

:root[data-theme='dark'] .avatar-dock {
  --dock-well-bg: radial-gradient(circle at 50% 34%, #223250 0%, #131d31 100%);
  --dock-well-ring: rgb(156 190 245 / 0.16);
  --dock-selected-glow: 0 4px 14px rgb(76 194 255 / 0.22);
  --dock-spinner-color: var(--ds-brand);
  --dock-spinner-glow: drop-shadow(0 0 3px rgb(76 194 255 / 0.36));
  --dock-breathe-sheen: radial-gradient(circle at 50% 34%, rgb(76 194 255 / 0.16), transparent 68%);
}

// 注册态直接贴合表单画布，底部以一条极细分割线与下方输入字段自然分区
.avatar-dock.is-register {
  padding-bottom: 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

// 编辑资料态与顶部大头像组成统一的“头像区”，底部分割线将其与昵称/邮箱/手机字段分开
.avatar-dock.is-edit {
  gap: 11px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.avatar-dock-head {
  display: flex;
  min-width: 0;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.avatar-dock-caption {
  display: flex;
  min-width: 0;
  align-items: baseline;
  gap: 8px;
}

.avatar-dock-label {
  flex: 0 0 auto;
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 650;
  line-height: 1.4;
}

.avatar-dock-selected-name {
  min-width: 0;
  overflow: hidden;
  color: var(--ds-text-primary);
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1.4;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.avatar-dock-status {
  color: var(--ds-text-muted);
  font-size: 11px;
  font-weight: 400;
  line-height: 1.4;
}

// 无框微操作：与登录表单“忘记密码？”共享克制的纯文本交互语言，不堆砌小方框按钮
.avatar-dock-shuffle {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 4px;
  padding: 2px 0;
  border: 0;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.4;
  white-space: nowrap;
  cursor: pointer;
  transition: color 140ms ease, transform 120ms var(--dock-ease);
}

.avatar-dock-shuffle svg {
  transition: transform 220ms var(--dock-ease);
}

.avatar-dock-shuffle.is-nudged svg {
  transform: rotate(180deg);
}

.avatar-dock-shuffle:active:not(:disabled) {
  transform: scale(0.96);
}

.avatar-dock-shuffle:focus-visible {
  outline: 2px solid var(--ds-focus-ring);
  outline-offset: 2px;
  border-radius: 2px;
}

.avatar-dock-shuffle:disabled {
  cursor: not-allowed;
  opacity: 0.45;
}

@media (hover: hover) and (pointer: fine) {
  .avatar-dock-shuffle:hover:not(:disabled) {
    color: var(--ds-brand);
  }
}

// =============== 单行 8 格精密选盘 ===============
.avatar-dock-rail {
  display: grid;
  grid-template-columns: repeat(8, minmax(0, 1fr));
  align-items: center;
  justify-items: center;
}

.avatar-dock.is-register .avatar-dock-rail {
  gap: 5px;
}

.avatar-dock.is-edit .avatar-dock-rail {
  gap: 9px;
}

.avatar-dock-slot {
  position: relative;
  display: grid;
  justify-items: center;
}

.avatar-dock-item {
  position: relative;
  display: block;
  padding: 0;
  overflow: hidden;
  border: 0;
  border-radius: 50%;
  background: var(--dock-well-bg);
  // 未选中项以轻度退后明度与饱和度收敛视觉噪音，令当前选中角色自然成为视觉焦点
  box-shadow: inset 0 0 0 1px var(--dock-well-ring);
  opacity: 0.72;
  filter: saturate(0.8);
  transform: scale(0.94);
  cursor: pointer;
  transition:
    transform 180ms var(--dock-ease),
    opacity 160ms ease,
    filter 180ms ease,
    box-shadow 180ms var(--dock-ease);
}

.avatar-dock-item.is-placeholder {
  cursor: default;
  pointer-events: none;
}

// 加载中的圆槽恢复足量对比度，让呼吸微光底与极细轨道环在日夜主题下都清晰可见
.avatar-dock-item.is-loading {
  opacity: 0.94;
  filter: none;
}

.avatar-dock-item.is-loading::before {
  position: absolute;
  inset: 0;
  border-radius: inherit;
  background: var(--dock-breathe-sheen);
  opacity: 0.5;
  pointer-events: none;
  content: '';
  animation: avatar-dock-breathe 1.6s ease-in-out infinite;
}

.avatar-dock.is-register .avatar-dock-item {
  width: 34px;
  height: 34px;
}

.avatar-dock.is-edit .avatar-dock-item {
  width: 40px;
  height: 40px;
}

.avatar-dock-item img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 1;
  pointer-events: none;
  transition: opacity 180ms var(--dock-ease);
}

.avatar-dock-item img.is-pending {
  opacity: 0;
}

.avatar-dock-loader {
  position: absolute;
  inset: 0;
  z-index: 1;
  display: grid;
  place-items: center;
  color: var(--dock-spinner-color);
  pointer-events: none;
}

.avatar-dock-spinner {
  display: block;
  width: 15px;
  height: 15px;
  filter: var(--dock-spinner-glow);
  transform-origin: center;
  animation: avatar-dock-spin 880ms linear infinite;
}

.avatar-dock.is-register .avatar-dock-spinner {
  width: 14px;
  height: 14px;
}

.avatar-dock.is-edit .avatar-dock-spinner {
  width: 16px;
  height: 16px;
}

.avatar-dock-spinner-track {
  stroke: currentColor;
  stroke-width: 1.6;
  stroke-opacity: 0.2;
}

.avatar-dock-spinner-arc {
  stroke: currentColor;
  stroke-width: 1.85;
  stroke-linecap: round;
}

.avatar-dock-item:active:not(:disabled):not(.is-placeholder) {
  transform: scale(0.9);
}

// 2px 呼吸留白双环：将哑光圆盘与 --ds-brand 选中环精准分离，单一强焦点不堆叠冗余装饰线
.avatar-dock-item.is-selected {
  z-index: 1;
  opacity: 1;
  filter: saturate(1);
  transform: scale(1.1);
  box-shadow:
    0 0 0 2px var(--ds-bg-panel),
    0 0 0 3.75px var(--ds-brand),
    var(--dock-selected-glow);
}

.avatar-dock-item.is-selected:active:not(:disabled) {
  transform: scale(1.04);
}

.avatar-dock-item:focus-visible {
  opacity: 1;
  filter: saturate(1);
  outline: 2px solid var(--ds-brand);
  outline-offset: 4px;
}

.avatar-dock-item:disabled {
  cursor: not-allowed;
  opacity: 0.45;
}

@media (hover: hover) and (pointer: fine) {
  .avatar-dock-item:hover:not(:disabled):not(.is-selected):not(.is-placeholder) {
    opacity: 1;
    filter: saturate(1);
    transform: scale(1.03);
    box-shadow: inset 0 0 0 1px var(--ds-border-strong);
  }
}

// 仅在编辑资料态且已切换预览其他头像时，在“当前已保存头像”下方显示一枚 4px 轻声锚点，避免与选中双环重复
.avatar-dock-indicator {
  position: absolute;
  bottom: -8px;
  left: 50%;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--ds-text-muted);
  opacity: 0;
  transform: translateX(-50%) scale(0.5);
  pointer-events: none;
  transition:
    opacity 160ms ease,
    transform 180ms var(--dock-ease);
}

.avatar-dock-slot.is-saved:not(.is-selected) .avatar-dock-indicator {
  opacity: 0.55;
  transform: translateX(-50%) scale(1);
}

@keyframes avatar-dock-spin {
  to {
    transform: rotate(360deg);
  }
}

@keyframes avatar-dock-breathe {
  0%,
  100% {
    opacity: 0.32;
  }
  50% {
    opacity: 0.78;
  }
}

@media (max-width: 440px) {
  .avatar-dock.is-edit .avatar-dock-rail {
    grid-template-columns: repeat(4, minmax(0, 1fr));
    row-gap: 10px;
  }
}

:global(.ds-page-animations-off) .avatar-dock-item.is-loading::before,
:global(.ds-page-animations-off) .avatar-dock-spinner {
  animation: none;
}

@media (prefers-reduced-motion: reduce) {
  .avatar-dock-shuffle,
  .avatar-dock-shuffle svg,
  .avatar-dock-item,
  .avatar-dock-item img,
  .avatar-dock-indicator {
    transition: none;
  }

  .avatar-dock-item.is-loading::before,
  .avatar-dock-spinner {
    animation: none;
  }

  .avatar-dock-shuffle.is-nudged svg,
  .avatar-dock-item,
  .avatar-dock-item:hover:not(:disabled):not(.is-selected):not(.is-placeholder),
  .avatar-dock-item.is-selected,
  .avatar-dock-item:active:not(:disabled):not(.is-placeholder) {
    transform: none;
  }
}
</style>
