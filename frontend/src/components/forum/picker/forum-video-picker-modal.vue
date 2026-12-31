<script setup lang="ts">
import {Film, FolderOpen, Plus, RefreshCw, Trash2, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {forumLimits} from '../../../composables/forum/useForumLimits'
import {useForumMediaPlayback} from '../../../composables/forum/useForumMediaPlayback'
import {buildForumMediaUrl, releaseForumLocalPreviews, selectForumVideos} from '../../../services/forum/forum'
import type {ForumResource, ForumSelectedLocalFile} from '../../../types/forum'
import {formatErrorMessage, formatFileSize} from '../../../utils/format'
import ForumResourcePickerShell from './forum-resource-picker-shell.vue'

// =============== 视频附件选择与预览指令面板 ===============
// 说明：统一承接工具栏与右侧检查栏的「视频」追加入口，展示 MP4 规格说明、多视频暂存队列、原生预览与真实元信息。
// 交互：呼出系统 MP4 文件选择器支持一次多选或继续追加多个视频；点击队列项切换预览，确认后批量插入正文不覆盖已有视频。
// 边界：关闭弹窗或移除队列项时主动释放未确认暂存视频的 previewToken，避免泄漏后端本地预览句柄。

const props = defineProps<{
  readonly show: boolean
  readonly currentLocal?: ForumSelectedLocalFile | null
  readonly currentRemote?: ForumResource | null
  readonly disabled?: boolean
}>()

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'confirm', files: ForumSelectedLocalFile[]): void
  (event: 'remove'): void
}>()

const message = useMessage()
const picking = ref(false)
const stagedFiles = ref<ForumSelectedLocalFile[]>([])
const activeStagedIndex = ref(0)
const previewError = ref(false)
const videoDuration = ref<number | null>(null)
const videoResolution = ref('')

let pickSequence = 0

const unlimitedResources = computed(() => forumLimits.value.post.unlimitedResources)
const unlimitedSingleFileSize = computed(() => forumLimits.value.files.unlimitedSingleFileSize)
const hasExistingVideo = computed(() => Boolean(props.currentLocal || props.currentRemote))

const activeStagedFile = computed(() => (
  stagedFiles.value[activeStagedIndex.value] ?? stagedFiles.value[0] ?? null
))

const stagedTotalBytes = computed(() => (
  stagedFiles.value.reduce((sum, file) => sum + Math.max(0, file.size || 0), 0)
))

const activeSource = computed(() => {
  if (activeStagedFile.value) {
    return {
      kind: 'staged' as const,
      name: activeStagedFile.value.name,
      size: activeStagedFile.value.size,
      url: activeStagedFile.value.previewUrl || '',
    }
  }
  if (props.currentLocal) {
    return {
      kind: 'local' as const,
      name: props.currentLocal.name,
      size: props.currentLocal.size,
      url: props.currentLocal.previewUrl || '',
    }
  }
  if (props.currentRemote) {
    return {
      kind: 'remote' as const,
      name: props.currentRemote.name || `视频 #${props.currentRemote.id}`,
      size: props.currentRemote.size ?? 0,
      url: buildForumMediaUrl(props.currentRemote.id),
    }
  }
  return null
})

const modalTitle = computed(() => {
  if (unlimitedResources.value) return '选择视频'
  if (activeStagedFile.value) return hasExistingVideo.value ? '替换视频' : '插入视频'
  return hasExistingVideo.value ? '视频附件' : '插入视频'
})

const formattedDuration = computed(() => {
  const sec = videoDuration.value
  if (sec === null || !Number.isFinite(sec) || sec <= 0) return ''
  const total = Math.round(sec)
  const mins = Math.floor(total / 60)
  const rem = total % 60
  return `${String(mins).padStart(2, '0')}:${String(rem).padStart(2, '0')}`
})

function resetMediaMetadata(): void {
  previewError.value = false
  videoDuration.value = null
  videoResolution.value = ''
}

function discardStagedPreview(): void {
  const tokens = stagedFiles.value.flatMap((file) => (file.previewToken ? [file.previewToken] : []))
  stagedFiles.value = []
  activeStagedIndex.value = 0
  if (tokens.length) void releaseForumLocalPreviews(tokens)
}

function removeStagedAt(index: number): void {
  if (picking.value || props.disabled) return
  const target = stagedFiles.value[index]
  if (!target) return
  stagedFiles.value.splice(index, 1)
  if (target.previewToken) void releaseForumLocalPreviews([target.previewToken])
  if (activeStagedIndex.value >= stagedFiles.value.length) {
    activeStagedIndex.value = Math.max(0, stagedFiles.value.length - 1)
  }
  resetMediaMetadata()
}

watch(() => activeSource.value?.url, () => {
  resetMediaMetadata()
})

watch(() => props.show, (open) => {
  pickSequence += 1
  if (!open) {
    discardStagedPreview()
    picking.value = false
    resetMediaMetadata()
    return
  }
  resetMediaMetadata()
})

onBeforeUnmount(() => {
  discardStagedPreview()
})

function handleLoadedMetadata(event: Event): void {
  const video = event.target as HTMLVideoElement | null
  if (!video) return
  if (Number.isFinite(video.duration) && video.duration > 0) {
    videoDuration.value = video.duration
  }
  if (video.videoWidth > 0 && video.videoHeight > 0) {
    videoResolution.value = `${video.videoWidth}×${video.videoHeight}`
  }
}

// =============== 选择本地视频、追加队列、确认与移除 ===============
async function handlePickVideo(append = false): Promise<void> {
  if (picking.value || props.disabled) return
  const seq = ++pickSequence
  picking.value = true
  try {
    const result = await selectForumVideos()
    if (!props.show || seq !== pickSequence) {
      void releaseForumLocalPreviews(result.files.flatMap((file) => (file.previewToken ? [file.previewToken] : [])))
      return
    }
    if (result.canceled || !result.files.length) return

    if (append && unlimitedResources.value && stagedFiles.value.length > 0) {
      const prevLen = stagedFiles.value.length
      stagedFiles.value = [...stagedFiles.value, ...result.files]
      activeStagedIndex.value = prevLen
    } else {
      discardStagedPreview()
      stagedFiles.value = unlimitedResources.value ? result.files : result.files.slice(0, 1)
      if (!unlimitedResources.value && result.files.length > 1) {
        void releaseForumLocalPreviews(result.files.slice(1).flatMap((file) => (file.previewToken ? [file.previewToken] : [])))
      }
      activeStagedIndex.value = 0
    }
    resetMediaMetadata()
  } catch (error) {
    if (props.show && seq === pickSequence) {
      message.error(formatErrorMessage(error))
    }
  } finally {
    if (seq === pickSequence) {
      picking.value = false
    }
  }
}

function handleConfirm(): void {
  const files = stagedFiles.value
  if (!files.length || picking.value) return
  // 所有权移交父组件，不再在此处释放 previewToken。
  stagedFiles.value = []
  activeStagedIndex.value = 0
  emit('confirm', files)
  emit('update:show', false)
}

function handleRemove(): void {
  if (picking.value) return
  discardStagedPreview()
  emit('remove')
  emit('update:show', false)
}

const {playForumVideo} = useForumMediaPlayback()
</script>

<template>
  <!-- ~ 视频选择与预览指令面板 -->
  <!-- * 说明：统一视频选择容器，支持一次多选或继续追加多个 MP4 视频，呈现原生视频预览、真实元信息与待插入队列 -->
  <!-- * 交互：选择本地文件后预览并自由增删队列，确认后批量追加插入正文光标处而不覆盖旧资源 -->
  <!-- * 依赖：ForumResourcePickerShell、selectForumVideos、releaseForumLocalPreviews 与 buildForumMediaUrl -->
  <!-- * 边界：仅允许 .mp4 文件；无上限模式下不限制个数与单文件体积，仅受账号剩余存储空间限制 -->
  <ForumResourcePickerShell
    :show="show"
    :title="modalTitle"
    size="compact"
    :close-disabled="picking"
    @update:show="emit('update:show', $event)"
  >
    <template #icon>
      <Film :size="15" :stroke-width="1.9" />
    </template>

    <template #header-extra>
      <span class="video-spec-pill type-mono">
        <template v-if="stagedFiles.length > 0">已选 {{ stagedFiles.length }} 个 · MP4</template>
        <template v-else>MP4</template>
      </span>
    </template>

    <!-- 视频预览态（已附带或刚选中的待插入队列） -->
    <div v-if="activeSource" class="video-stage-wrap">
      <div class="video-player-frame" :class="{'has-video': Boolean(activeSource.url && !previewError)}">
        <video
          v-if="activeSource.url && !previewError"
          :key="activeSource.url"
          class="video-player"
          :src="activeSource.url"
          controls
          preload="metadata"
          @play="playForumVideo"
          @loadedmetadata="handleLoadedMetadata"
          @error="previewError = true"
        />
        <div v-else class="video-fallback">
          <Film :size="20" :stroke-width="1.7" />
          <p class="video-fallback-title">
            {{ previewError ? '当前视频预览无法播放，仍可按原 MP4 文件提交' : '视频文件已就绪' }}
          </p>
          <span class="video-fallback-name type-mono">{{ activeSource.name }}</span>
        </div>
      </div>

      <!-- 多视频待插入队列条 -->
      <div v-if="stagedFiles.length > 0" class="video-queue-strip" aria-label="待插入视频队列">
        <div
          v-for="(file, idx) in stagedFiles"
          :key="`${file.path}-${idx}`"
          class="video-queue-chip"
          :class="{'is-active': idx === activeStagedIndex}"
          @click="activeStagedIndex = idx"
        >
          <Film :size="12" class="queue-chip-icon" aria-hidden="true" />
          <span class="queue-chip-name type-mono" :title="file.name">{{ file.name }}</span>
          <span v-if="file.size > 0" class="queue-chip-size type-mono">{{ formatFileSize(file.size) }}</span>
          <button
            type="button"
            class="queue-chip-remove"
            title="从队列移除"
            aria-label="从队列移除"
            :disabled="picking || disabled"
            @click.stop="removeStagedAt(idx)"
          >
            <X :size="11" />
          </button>
        </div>

        <button
          v-if="unlimitedResources"
          type="button"
          class="video-queue-add"
          :disabled="picking || disabled"
          @click="handlePickVideo(true)"
        >
          <Plus :size="12" />
          <span>继续添加</span>
        </button>
      </div>
    </div>

    <!-- 空选择态 -->
    <div v-else class="video-empty-wrap">
      <button
        type="button"
        class="video-pick-surface"
        :disabled="picking || disabled"
        @click="handlePickVideo(false)"
      >
        <span class="pick-icon" aria-hidden="true">
          <Film :size="22" :stroke-width="1.65" />
        </span>
        <span class="pick-title">{{ picking ? '正在打开文件选择器…' : '选择本地 MP4 视频' }}</span>
        <span class="pick-sub">
          {{ unlimitedResources ? '支持多选追加，选择后可在此预览时长与分辨率，确认后批量插入正文' : '选择后将在此加载预览与时长信息，确认后插入正文光标处' }}
        </span>
      </button>
    </div>

    <template #inspector>
      <div class="rp-inspector">
        <div v-if="activeSource" class="rp-inspector-main">
          <span class="rp-inspector-title type-mono" :title="activeSource.name">{{ activeSource.name }}</span>
          <span class="rp-micro-tag">{{ activeSource.kind === 'staged' ? (stagedFiles.length > 1 ? `待插入 ${stagedFiles.length} 个` : '待插入') : '当前附带' }}</span>
          <span v-if="activeSource.size > 0" class="rp-inspector-muted type-mono">
            {{ formatFileSize(activeSource.size) }}
          </span>
          <template v-if="formattedDuration">
            <span class="rp-inspector-sep" aria-hidden="true">·</span>
            <span class="rp-inspector-muted type-mono">{{ formattedDuration }}</span>
          </template>
          <template v-if="videoResolution">
            <span class="rp-inspector-sep" aria-hidden="true">·</span>
            <span class="rp-inspector-muted type-mono">{{ videoResolution }}</span>
          </template>
          <template v-if="stagedFiles.length > 1 && stagedTotalBytes > 0">
            <span class="rp-inspector-sep" aria-hidden="true">·</span>
            <span class="rp-inspector-muted type-mono">总计 {{ formatFileSize(stagedTotalBytes) }}</span>
          </template>
        </div>
        <div v-else class="rp-inspector-main">
          <span class="rp-inspector-metric">容器 <strong class="type-mono">MP4 (.mp4)</strong></span>
          <span class="rp-inspector-sep" aria-hidden="true">·</span>
          <span class="rp-inspector-muted">
            {{ unlimitedResources && unlimitedSingleFileSize ? '不限个数与单文件体积，仅受账号剩余存储空间限制' : '支持选择本地 MP4 视频插入正文' }}
          </span>
        </div>
      </div>
    </template>

    <template #footer-left>
      <button
        v-if="hasExistingVideo && !activeStagedFile && !unlimitedResources"
        type="button"
        class="rp-footer-action is-danger"
        :disabled="picking || disabled"
        @click="handleRemove"
      >
        <Trash2 :size="13" />
        <span>移除视频</span>
      </button>
      <button
        v-else-if="activeStagedFile && unlimitedResources"
        type="button"
        class="rp-footer-action"
        :disabled="picking || disabled"
        @click="handlePickVideo(true)"
      >
        <Plus :size="13" />
        <span>继续添加视频</span>
      </button>
      <button
        v-else-if="activeStagedFile"
        type="button"
        class="rp-footer-action"
        :disabled="picking || disabled"
        @click="handlePickVideo(false)"
      >
        <RefreshCw :size="13" :class="{'rp-spin': picking}" />
        <span>重新选择</span>
      </button>
    </template>

    <template #footer-right>
      <n-button size="small" secondary :disabled="picking" @click="emit('update:show', false)">
        {{ activeSource && !activeStagedFile ? '关闭' : '取消' }}
      </n-button>
      <n-button
        v-if="activeStagedFile"
        size="small"
        type="primary"
        :disabled="picking || disabled"
        @click="handleConfirm"
      >
        {{ stagedFiles.length > 1 ? `插入全部 (${stagedFiles.length} 个视频)` : '插入到正文' }}
      </n-button>
      <n-button
        v-else
        size="small"
        type="primary"
        :loading="picking"
        :disabled="disabled"
        @click="handlePickVideo(false)"
      >
        <template #icon><FolderOpen :size="14" /></template>
        {{ hasExistingVideo && !unlimitedResources ? '更换视频' : '选择本地视频' }}
      </n-button>
    </template>
  </ForumResourcePickerShell>
</template>

<style scoped lang="scss">
@use '../../../styles/forum-resource-picker';

.video-spec-pill {
  font-size: 11px;
  color: var(--ds-text-muted);
  font-variant-numeric: tabular-nums;
}

.video-stage-wrap {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px 16px;
  background: var(--ds-bg-panel-elevated);
}

.video-player-frame {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  min-height: 196px;
  max-height: 276px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  overflow: hidden;

  &.has-video {
    background: #080b12;
  }
}

.video-player {
  display: block;
  width: 100%;
  max-height: 276px;
  object-fit: contain;
  background: #080b12;
}

.video-queue-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  max-height: 84px;
  overflow-y: auto;
}

.video-queue-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 240px;
  height: 26px;
  padding: 0 5px 0 8px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  cursor: pointer;
  transition: border-color 130ms ease, background-color 130ms ease, color 130ms ease;

  &:hover {
    border-color: var(--ds-border-default);
    color: var(--ds-text-primary);
  }

  &.is-active {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
    color: var(--ds-brand);
  }
}

.queue-chip-icon {
  flex-shrink: 0;
}

.queue-chip-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

.queue-chip-size {
  font-size: 10.5px;
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.queue-chip-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;

  &:hover:not(:disabled) {
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }
}

.video-queue-add {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 8px;
  border: 1px dashed var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;

  &:hover:not(:disabled) {
    border-color: var(--ds-brand);
    color: var(--ds-brand);
    background: var(--ds-active-bg);
  }

  &:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
}

.video-fallback {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 28px 18px;
  color: var(--ds-text-secondary);
  text-align: center;
}

.video-fallback-title {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.video-fallback-name {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

.video-empty-wrap {
  padding: 16px;
  background: var(--ds-bg-panel-elevated);
}

.video-pick-surface {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 7px;
  width: 100%;
  min-height: 176px;
  padding: 20px 18px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  font: inherit;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);

    .pick-icon {
      color: var(--ds-brand);
    }
  }

  &:focus-visible {
    outline: 1.5px solid var(--ds-brand);
    outline-offset: -1.5px;
  }

  &:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
}

.pick-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--ds-text-secondary);
  transition: color 140ms ease;
}

.pick-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.pick-sub {
  font-size: 12px;
  color: var(--ds-text-muted);
  text-align: center;
}
</style>
