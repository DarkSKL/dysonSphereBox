<script setup lang="ts">
import {AlertTriangle, FileArchive, FileCode2, Film, Image as ImageIcon, Package, Trash2} from '@lucide/vue'
import {NodeViewWrapper, type NodeViewProps} from '@tiptap/vue-3'
import {computed, ref, watch} from 'vue'
import {buildForumMediaUrl} from '../../services/forum'
import type {ForumDraftBindings, ForumResource} from '../../types/forum'
import {isNumericResourceSlot} from '../../utils/forum-markdown'
import {formatFileSize} from '../../utils/format'

// =============== 编辑器内嵌资源块视图 ===============
// 说明：在所见即所得正文中原位预览新选本地文件、编辑态已有远端媒体/附件与已下架占位提示。
// 交互：提供简洁单操作「移除」按钮；远端资源移除仅删除正文节点，支持编辑器撤销恢复。
// 边界：不暴露内部槽位标签语法；未绑定或已下架节点展示清晰中文警示。

const props = defineProps<NodeViewProps>()

const slot = computed(() => String(props.node.attrs.slot || ''))
const bindings = computed<ForumDraftBindings>(() => {
  const getter = props.extension.options?.getBindings as (() => ForumDraftBindings) | undefined
  return getter ? getter() : {images: {}, video: null, blueprint: null, mod: null, save: null}
})

const imageFile = computed(() => (/^image[1-8]$/.test(slot.value) ? bindings.value.images[slot.value] ?? null : null))
const videoFile = computed(() => (slot.value === 'video' ? bindings.value.video : null))
const blueprintDraft = computed(() => (slot.value === 'blueprint' ? bindings.value.blueprint : null))
const modDraft = computed(() => (slot.value === 'mod' ? bindings.value.mod : null))
const saveFile = computed(() => (slot.value === 'save' ? bindings.value.save : null))

const remoteResource = computed<ForumResource | null>(() => (
  isNumericResourceSlot(slot.value) ? bindings.value.remote?.[slot.value] ?? null : null
))
const takenDownInfo = computed(() => (
  isNumericResourceSlot(slot.value) ? bindings.value.takenDown?.[slot.value] ?? null : null
))

const isBound = computed(() => Boolean(
  imageFile.value || videoFile.value || blueprintDraft.value || modDraft.value || saveFile.value || remoteResource.value,
))

// 图片预览裂图兜底状态：仅当实际预览地址变更时重置，避免无效 URL 反复重绘。
const remoteImageUrl = computed(() => (
  remoteResource.value && remoteResource.value.type === 'image'
    ? buildForumMediaUrl(remoteResource.value.id)
    : ''
))
const activeImageUrl = computed(() => imageFile.value?.previewUrl || remoteImageUrl.value)
const imageFailed = ref(false)
watch(activeImageUrl, () => {
  imageFailed.value = false
})

function removeLocalAndNode(): void {
  const currentSlot = slot.value
  props.deleteNode()
  const onRemove = props.extension.options?.onRemoveSlot as ((slot: string) => void) | undefined
  if (onRemove && currentSlot) {
    onRemove(currentSlot)
  }
}

function removeNodeOnly(): void {
  props.deleteNode()
}

function remoteResourceSubtext(res: ForumResource): string {
  const size = res.size ?? 0
  if (res.type === 'blueprint') {
    return size > 0 ? `戴森球蓝图 · ${formatFileSize(size)}` : '戴森球蓝图'
  }
  if (res.type === 'mod') {
    if (res.source === 'thunderstore' && res.namespace && res.packageName) {
      return `Thunderstore · ${res.namespace}/${res.packageName}${res.version ? ` v${res.version}` : ''}`
    }
    return size > 0 ? `模组压缩包 · ${formatFileSize(size)}` : '模组资源'
  }
  if (res.type === 'save') {
    return size > 0 ? `戴森球存档 · ${formatFileSize(size)}` : '戴森球存档'
  }
  return size > 0 ? formatFileSize(size) : ''
}
</script>

<template>
  <!-- ~ 编辑器内嵌资源块 -->
  <!-- * 说明：自然呈现图片、视频与游戏资源附件卡，隐藏底层槽位语法 -->
  <!-- * 交互：支持拖拽排序与点击右上角按钮移除；已下架资源提供明确移除引导 -->
  <!-- * 边界：远端媒体统一经鉴权代理地址加载；未识别或已下架节点显示警示态 -->
  <NodeViewWrapper
    class="forum-node-wrapper"
    :class="{'is-selected': selected, 'is-unbound': !isBound || Boolean(takenDownInfo)}"
    :data-slot="slot"
    contenteditable="false"
  >
    <!-- 新选本地图片 -->
    <template v-if="imageFile">
      <div class="node-media-card">
        <div class="node-head">
          <ImageIcon :size="14" class="node-head-icon" />
          <span class="node-meta" :title="imageFile.name">{{ imageFile.name }} · {{ formatFileSize(imageFile.size) }}</span>
          <button type="button" class="node-remove-btn" title="移除图片" @click="removeLocalAndNode">
            <Trash2 :size="13" />
            <span>移除</span>
          </button>
        </div>
        <div class="node-image-frame">
          <img
            v-if="imageFile.previewUrl && !imageFailed"
            :key="imageFile.previewUrl"
            :src="imageFile.previewUrl"
            :alt="imageFile.name"
            draggable="false"
            @error="imageFailed = true"
          />
          <div v-else class="node-preview-fallback">
            {{ imageFailed ? `图片预览加载失败（${imageFile.name}）` : `图片已选择（${imageFile.name}）` }}
          </div>
        </div>
      </div>
    </template>

    <!-- 已有远端图片 -->
    <template v-else-if="remoteResource && remoteResource.type === 'image'">
      <div class="node-media-card">
        <div class="node-head">
          <ImageIcon :size="14" class="node-head-icon" />
          <span class="node-meta" :title="remoteResource.name || '已上传图片'">
            {{ remoteResource.name || '已上传图片' }}<template v-if="(remoteResource.size ?? 0) > 0"> · {{ formatFileSize(remoteResource.size ?? 0) }}</template>
          </span>
          <button type="button" class="node-remove-btn" title="从正文移除此图片" @click="removeNodeOnly">
            <Trash2 :size="13" />
            <span>移除</span>
          </button>
        </div>
        <div class="node-image-frame">
          <img
            v-if="remoteImageUrl && !imageFailed"
            :key="remoteImageUrl"
            :src="remoteImageUrl"
            :alt="remoteResource.name || '图片'"
            draggable="false"
            @error="imageFailed = true"
          />
          <div v-else class="node-preview-fallback">
            图片加载失败（{{ remoteResource.name || `资源 #${remoteResource.id}` }}）
          </div>
        </div>
      </div>
    </template>

    <!-- 新选本地视频 -->
    <template v-else-if="videoFile">
      <div class="node-media-card">
        <div class="node-head">
          <Film :size="14" class="node-head-icon" />
          <span class="node-meta" :title="videoFile.name">{{ videoFile.name }} · {{ formatFileSize(videoFile.size) }}</span>
          <button type="button" class="node-remove-btn" title="移除视频" @click="removeLocalAndNode">
            <Trash2 :size="13" />
            <span>移除</span>
          </button>
        </div>
        <div class="node-video-frame">
          <video v-if="videoFile.previewUrl" :src="videoFile.previewUrl" controls preload="metadata" />
          <div v-else class="node-preview-fallback">视频已选择（{{ videoFile.name }}）</div>
        </div>
      </div>
    </template>

    <!-- 已有远端视频 -->
    <template v-else-if="remoteResource && remoteResource.type === 'video'">
      <div class="node-media-card">
        <div class="node-head">
          <Film :size="14" class="node-head-icon" />
          <span class="node-meta" :title="remoteResource.name || '已上传视频'">
            {{ remoteResource.name || '已上传视频' }}<template v-if="(remoteResource.size ?? 0) > 0"> · {{ formatFileSize(remoteResource.size ?? 0) }}</template>
          </span>
          <button type="button" class="node-remove-btn" title="从正文移除此视频" @click="removeNodeOnly">
            <Trash2 :size="13" />
            <span>移除</span>
          </button>
        </div>
        <div class="node-video-frame">
          <video :src="buildForumMediaUrl(remoteResource.id)" controls preload="metadata" />
        </div>
      </div>
    </template>

    <!-- 新选本地蓝图 -->
    <template v-else-if="blueprintDraft">
      <div class="node-resource-card">
        <div class="node-resource-icon"><FileCode2 :size="18" /></div>
        <div class="node-resource-body">
          <div class="node-resource-title">{{ blueprintDraft.name }}</div>
          <div class="node-resource-sub">
            {{ blueprintDraft.mode === 'file' ? `蓝图文件 · ${formatFileSize(blueprintDraft.file?.size ?? 0)}` : `蓝图编码 · ${(blueprintDraft.blueprintCode?.length ?? 0)} 字符` }}
          </div>
        </div>
        <button type="button" class="node-remove-btn" title="移除蓝图" @click="removeLocalAndNode">
          <Trash2 :size="13" />
          <span>移除</span>
        </button>
      </div>
    </template>

    <!-- 新选本地模组 -->
    <template v-else-if="modDraft">
      <div class="node-resource-card">
        <div class="node-resource-icon"><Package :size="18" /></div>
        <div class="node-resource-body">
          <div class="node-resource-title">{{ modDraft.label }}</div>
          <div class="node-resource-sub">
            <span v-if="modDraft.mode === 'file'">模组压缩包 · {{ formatFileSize(modDraft.file?.size ?? 0) }}</span>
            <span v-else>
              Thunderstore 市场
              <template v-if="modDraft.namespace && modDraft.packageName"> · {{ modDraft.namespace }}/{{ modDraft.packageName }}</template>
              <template v-if="modDraft.version"> v{{ modDraft.version }}</template>
            </span>
          </div>
        </div>
        <button type="button" class="node-remove-btn" title="移除模组" @click="removeLocalAndNode">
          <Trash2 :size="13" />
          <span>移除</span>
        </button>
      </div>
    </template>

    <!-- 新选本地存档 -->
    <template v-else-if="saveFile">
      <div class="node-resource-card">
        <div class="node-resource-icon"><FileArchive :size="18" /></div>
        <div class="node-resource-body">
          <div class="node-resource-title">{{ saveFile.name }}</div>
          <div class="node-resource-sub">戴森球存档 (.dsv) · {{ formatFileSize(saveFile.size) }}</div>
        </div>
        <button type="button" class="node-remove-btn" title="移除存档" @click="removeLocalAndNode">
          <Trash2 :size="13" />
          <span>移除</span>
        </button>
      </div>
    </template>

    <!-- 已有远端游戏资源（蓝图 / 模组 / 存档） -->
    <template v-else-if="remoteResource">
      <div class="node-resource-card">
        <div class="node-resource-icon">
          <FileCode2 v-if="remoteResource.type === 'blueprint'" :size="18" />
          <Package v-else-if="remoteResource.type === 'mod'" :size="18" />
          <FileArchive v-else :size="18" />
        </div>
        <div class="node-resource-body">
          <div class="node-resource-title">{{ remoteResource.name || '已附带资源' }}</div>
          <div class="node-resource-sub">{{ remoteResourceSubtext(remoteResource) }}</div>
        </div>
        <button type="button" class="node-remove-btn" title="从正文移除此附件" @click="removeNodeOnly">
          <Trash2 :size="13" />
          <span>移除</span>
        </button>
      </div>
    </template>

    <!-- 已下架远端资源占位 -->
    <template v-else-if="takenDownInfo">
      <div class="node-resource-card is-warning">
        <div class="node-resource-icon is-warning"><AlertTriangle :size="17" /></div>
        <div class="node-resource-body">
          <div class="node-resource-title">此资源已被下架</div>
          <div class="node-resource-sub">该附件当前不可用，请移除后再保存或重新提交。</div>
        </div>
        <button type="button" class="node-remove-btn is-warning-action" @click="removeNodeOnly">
          <Trash2 :size="13" />
          <span>移除</span>
        </button>
      </div>
    </template>

    <!-- 未关联占位 -->
    <template v-else>
      <div class="node-resource-card is-warning">
        <div class="node-resource-icon is-warning"><AlertTriangle :size="17" /></div>
        <div class="node-resource-body">
          <div class="node-resource-title">附件尚未关联内容</div>
          <div class="node-resource-sub">请通过上方工具栏重新选择附件，或直接移除该占位。</div>
        </div>
        <button type="button" class="node-remove-btn is-warning-action" @click="removeNodeOnly">
          <Trash2 :size="13" />
          <span>移除</span>
        </button>
      </div>
    </template>
  </NodeViewWrapper>
</template>

<style scoped lang="scss">
.forum-node-wrapper {
  margin: 14px 0;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-panel);
  overflow: hidden;
  transition: border-color 150ms ease, background-color 150ms ease;
  user-select: none;
  scroll-margin-top: 24px;

  &.is-selected {
    border-color: var(--ds-brand);
    box-shadow: 0 0 0 1px var(--ds-brand);
  }

  &.is-unbound {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
  }

  &.is-outline-flash {
    border-color: var(--ds-brand);
    background: var(--ds-active-bg);
  }
}

.node-media-card {
  display: flex;
  flex-direction: column;
}

.node-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
  font-size: 12px;
}

.node-head-icon {
  color: var(--ds-text-muted);
  flex-shrink: 0;
}

.node-meta {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-secondary);
}

.node-remove-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 9px;
  border-radius: 4px;
  border: 1px solid var(--ds-border-subtle);
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 140ms ease, border-color 140ms ease, color 140ms ease;

  &:hover {
    border-color: var(--ds-error-border);
    background: var(--ds-error-bg);
    color: var(--ds-error);
  }

  &.is-warning-action {
    border-color: var(--ds-warning-border);
    color: var(--ds-warning);

    &:hover {
      border-color: var(--ds-error-border);
      background: var(--ds-error-bg);
      color: var(--ds-error);
    }
  }
}

.node-image-frame {
  padding: 12px;
  display: flex;
  justify-content: center;
  background: var(--ds-bg-panel);

  img {
    max-width: 100%;
    max-height: 320px;
    border-radius: 4px;
    object-fit: contain;
  }
}

.node-video-frame {
  padding: 12px;
  background: var(--ds-bg-panel);

  video {
    width: 100%;
    max-height: 320px;
    border-radius: 4px;
    background: #000;
  }
}

.node-preview-fallback {
  padding: 16px;
  font-size: 12.5px;
  color: var(--ds-text-muted);
}

.node-resource-card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
}

.node-resource-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 6px;
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  flex-shrink: 0;

  &.is-warning {
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

.node-resource-body {
  flex: 1;
  min-width: 0;
}

.node-resource-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ds-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.node-resource-sub {
  margin-top: 3px;
  font-size: 12px;
  color: var(--ds-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
