<script setup lang="ts">
import {
  AlertTriangle,
  ChevronDown,
  Code2,
  Copy,
  FolderOpen,
  RefreshCw,
  Trash2,
} from '@lucide/vue'
import {computed, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import type {environment, sphereblueprint} from '../../../../wailsjs/go/models'
import type {SphereBlueprint} from '../../../packages/dyson-sphere/src/blueprint'
import {formatErrorMessage, formatFileSize} from '../../../utils/format'
import OrbitalLoader from '../../common/orbital-loader.vue'
import SpherePreviewPanel from '../blueprint/sphere-preview-panel.vue'

// =============== 内置 3D 球壳预览抽屉 ===============
// 说明：右侧宽幅抽屉内以全高 3D 舞台呈现 DYBP 戴森球壳与太阳帆轨道（支持左/中键拖动旋转与骨架/壳面/帆轨道即时开关），
//       底部提供可折叠 DYBP 原文编码区与复制、目录、删除快捷操作。
// 交互：默认折叠原文区最大化 3D 视野；由右键菜单「查看球壳码原文」打开时自动展开原文区。
// 边界：关闭或页面失活时立即卸载 SpherePreviewPanel 释放 WebGL 上下文，并通过版本号防竞态。

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly active: boolean
  readonly asset: environment.ManagedAsset | null
  readonly initialExpandCode?: boolean
  readonly loadPreview: (id: string) => Promise<environment.ShellPreviewDetail>
}>(), {
  initialExpandCode: false,
})

const emit = defineEmits<{
  (event: 'update:show', visible: boolean): void
  (event: 'after-leave'): void
  (event: 'copy-code', id: string): void
  (event: 'open-directory'): void
  (event: 'delete', asset: environment.ManagedAsset): void
}>()

// =============== 加载态与版本号防竞态 ===============
const detail = ref<environment.ShellPreviewDetail | null>(null)
const loading = ref(false)
const errorMessage = ref('')
const codeExpanded = ref(false)
let loadSeq = 0

function handleEscape(event: KeyboardEvent): void {
  if (event.key !== 'Escape' || !props.show || !props.active || event.defaultPrevented) return
  const target = event.target instanceof HTMLElement ? event.target : null
  if (target?.closest('input, textarea, select, [contenteditable="true"]')) return
  const dialog = target?.closest('[role="dialog"]')
  const drawer = target?.closest('.n-drawer, .n-drawer-container')
  if (dialog && !drawer) return
  emit('update:show', false)
}

const setEscapeListener = (enabled: boolean): void => {
  if (enabled) window.addEventListener('keydown', handleEscape, true)
  else window.removeEventListener('keydown', handleEscape, true)
}

function normalizeBlueprint(raw?: sphereblueprint.Blueprint | null): SphereBlueprint | null {
  if (!raw) return null
  return {
    type: raw.type ?? 0,
    gameVersion: raw.gameVersion ?? '',
    layers: (raw.layers ?? []).map((layer) => ({
      id: layer.id ?? 0,
      radius: layer.radius ?? 0,
      rotation: Array.isArray(layer.rotation) && layer.rotation.length === 4 ? layer.rotation : [0, 0, 0, 1],
      visible: Boolean(layer.visible),
      nodes: (layer.nodes ?? []).map((node) => ({
        id: node.id ?? 0,
        pos: Array.isArray(node.pos) && node.pos.length === 3 ? node.pos : [0, 0, 0],
        color: node.color ?? 0,
        proto: node.proto ?? 0,
      })),
      frames: (layer.frames ?? []).map((frame) => ({
        id: frame.id ?? 0,
        a: frame.a ?? 0,
        b: frame.b ?? 0,
        euler: Boolean(frame.euler),
        color: frame.color ?? 0,
        proto: frame.proto ?? 0,
      })),
      shells: (layer.shells ?? []).map((shell) => ({
        id: shell.id ?? 0,
        nodes: Array.isArray(shell.nodes) ? shell.nodes : [],
        seed: shell.seed ?? 0,
        color: shell.color ?? 0,
        proto: shell.proto ?? 0,
      })),
      gridMode: layer.gridMode ?? 0,
      cellColors: layer.cellColors ?? '',
    })),
    orbits: (raw.orbits ?? []).map((orbit) => ({
      id: orbit.id ?? 0,
      radius: orbit.radius ?? 0,
      rotation: Array.isArray(orbit.rotation) && orbit.rotation.length === 4 ? orbit.rotation : [0, 0, 0, 1],
      enabled: Boolean(orbit.enabled),
      visible: Boolean(orbit.visible),
      hsva: Array.isArray(orbit.hsva) && orbit.hsva.length === 4 ? orbit.hsva : [0, 0, 0, 1],
    })),
  }
}

async function fetchDetail(): Promise<void> {
  const target = props.asset
  const seq = ++loadSeq
  detail.value = null
  errorMessage.value = ''

  if (!props.show || !props.active || !target) {
    loading.value = false
    return
  }

  loading.value = true
  try {
    const result = await props.loadPreview(target.id)
    if (seq !== loadSeq || !props.show || !props.active) return
    detail.value = result
  } catch (error) {
    if (seq !== loadSeq || !props.show || !props.active) return
    errorMessage.value = formatErrorMessage(error) || '戴森球壳模型解析失败'
  } finally {
    if (seq === loadSeq) {
      loading.value = false
    }
  }
}

watch(
  () => [props.show, props.active, props.asset?.id] as const,
  ([visible, isActive, assetId]) => {
    setEscapeListener(visible && isActive)
    // 页面失活时立即释放 WebGL 与数据；抽屉普通关闭时保持画面至退场动画完成后在 handleAfterLeave 中清理，避免闪烁与空态跳变。
    if (!isActive) {
      loadSeq += 1
      loading.value = false
      detail.value = null
      errorMessage.value = ''
      codeExpanded.value = false
      return
    }
    if (!visible) {
      loadSeq += 1
      loading.value = false
      return
    }
    codeExpanded.value = Boolean(props.initialExpandCode)
    if (!assetId) return
    if (detail.value?.asset?.id === assetId && !errorMessage.value) return
    void fetchDetail()
  },
  {immediate: true},
)

onDeactivated(() => setEscapeListener(false))
onBeforeUnmount(() => setEscapeListener(false))

function handleAfterLeave(): void {
  if (props.show) return
  loadSeq += 1
  loading.value = false
  detail.value = null
  errorMessage.value = ''
  codeExpanded.value = false
  emit('after-leave')
}

watch(
  () => props.initialExpandCode,
  (expand) => {
    if (props.show && expand) {
      codeExpanded.value = true
    }
  },
)

const activeAsset = computed(() => detail.value?.asset ?? props.asset)

const normalizedBlueprint = computed<SphereBlueprint | null>(() => (
  normalizeBlueprint(detail.value?.blueprint)
))

const summaryLine = computed(() => {
  const d = detail.value
  if (!d) return ''
  const parts: string[] = []
  if (d.kind === 3 || d.layerCount === 0) {
    const orbitSuffix = d.orbitCount > 0 ? `（${d.enabledOrbitCount} 启用）` : ''
    parts.push(`${d.orbitCount} 条太阳帆轨道${orbitSuffix}`)
  } else {
    const hiddenSuffix = d.hiddenLayerCount > 0 ? `（${d.hiddenLayerCount} 隐藏）` : ''
    parts.push(`${d.layerCount} 层${hiddenSuffix}`)
    parts.push(`${d.nodeCount.toLocaleString('zh-CN')} 节点`)
    parts.push(`${d.frameCount.toLocaleString('zh-CN')} 框架`)
    parts.push(`${d.shellCount.toLocaleString('zh-CN')} 壳面`)
    if (d.orbitCount > 0) {
      parts.push(`${d.orbitCount} 轨道`)
    }
  }
  if (d.hasCellColors) {
    parts.push('逐格涂装')
  }
  return parts.join(' · ')
})

const rawCodeLengthText = computed(() => {
  const len = detail.value?.code?.length ?? 0
  return len > 0 ? `${len.toLocaleString('zh-CN')} 字符` : ''
})
</script>

<template>
  <!-- ~ 内置 3D 球壳预览抽屉 -->
  <!-- * 说明：右侧宽幅抽屉承载戴森球壳实时三维预览，附精炼统计头、可折叠 DYBP 原文面板与底部快捷操作 -->
  <!-- * 交互：支持左/中键拖动旋转、滚轮缩放、骨架/壳面/帆轨道即时开关、展开查看原文与一键复制编码 -->
  <!-- * 依赖：SpherePreviewPanel（packages/dyson-sphere）与 EnvironmentManagerService.GetShellPreview -->
  <!-- * 边界：仅只读预览；页面失活或关闭抽屉时卸载 WebGL 画布避免显存泄漏 -->
  <n-drawer
    v-if="active"
    :show="show"
    width="min(68vw, 960px)"
    placement="right"
    :trap-focus="false"
    @update:show="emit('update:show', $event)"
    @after-leave="handleAfterLeave"
  >
    <n-drawer-content
      closable
      body-content-style="padding: 0; height: 100%; display: flex; flex-direction: column; overflow: hidden;"
      footer-style="padding: 10px 18px;"
    >
      <template #header>
        <div class="shell-drawer-head">
          <div class="shell-head-row">
            <strong class="shell-head-title">{{ activeAsset?.name || '球壳预览' }}</strong>
            <span v-if="detail?.kindLabel" class="shell-kind-tag">{{ detail.kindLabel }}</span>
            <span v-if="detail?.gameVersion" class="shell-version type-mono">v{{ detail.gameVersion }}</span>
          </div>
          <p v-if="summaryLine" class="shell-head-summary type-display">
            {{ summaryLine }}
          </p>
        </div>
      </template>

      <div class="shell-drawer-body">
        <!-- 全高 3D 预览舞台 -->
        <div class="shell-stage-wrap">
          <SpherePreviewPanel
            v-if="active && normalizedBlueprint"
            :blueprint="normalizedBlueprint"
            :primary-drag="true"
            :show-appearance-controls="true"
          />

          <div v-else-if="loading" class="shell-stage-state" role="status">
            <OrbitalLoader size="md" />
            <span>正在解析戴森球壳模型…</span>
          </div>

          <div v-else-if="errorMessage" class="shell-stage-state is-error" role="alert">
            <AlertTriangle :size="22" :stroke-width="1.7" />
            <strong>球壳 3D 模型解析失败</strong>
            <span>{{ errorMessage }}</span>
            <n-button size="tiny" secondary @click="fetchDetail">
              <template #icon><RefreshCw :size="12" :stroke-width="1.8" /></template>
              重试
            </n-button>
          </div>

          <div v-else class="shell-stage-state">
            <span>该球壳文件未包含可渲染的戴森球或太阳帆轨道结构。</span>
          </div>
        </div>

        <!-- 可折叠 DYBP: 原文编码面板 -->
        <section v-if="codeExpanded" class="shell-code-panel" aria-label="DYBP 球壳编码原文">
          <div class="shell-code-bar">
            <div class="shell-code-bar-left">
              <Code2 :size="13.5" :stroke-width="1.8" aria-hidden="true" />
              <span>DYBP: 球壳编码原文</span>
              <span v-if="rawCodeLengthText" class="shell-code-len type-mono">{{ rawCodeLengthText }}</span>
            </div>
            <div class="shell-code-bar-actions">
              <n-button
                v-if="activeAsset"
                size="tiny"
                quaternary
                @click="emit('copy-code', activeAsset.id)"
              >
                <template #icon><Copy :size="12" :stroke-width="1.8" /></template>
                复制
              </n-button>
              <n-button size="tiny" quaternary @click="codeExpanded = false">
                <template #icon><ChevronDown :size="13" :stroke-width="1.8" /></template>
                收起
              </n-button>
            </div>
          </div>
          <pre class="shell-code-pre type-mono">{{ detail?.code || (loading ? '正在读取球壳编码…' : '暂无可用球壳编码') }}</pre>
        </section>
      </div>

      <template #footer>
        <div class="shell-drawer-footer">
          <span v-if="activeAsset" class="shell-footer-meta type-mono">
            {{ activeAsset.fileName }} · {{ formatFileSize(activeAsset.sizeBytes) }}
          </span>
          <div class="shell-footer-actions">
            <n-button
              v-if="activeAsset"
              size="small"
              type="primary"
              @click="emit('copy-code', activeAsset.id)"
            >
              <template #icon><Copy :size="14" :stroke-width="1.8" /></template>
              复制球壳码
            </n-button>
            <n-button size="small" secondary @click="codeExpanded = !codeExpanded">
              <template #icon><Code2 :size="14" :stroke-width="1.8" /></template>
              {{ codeExpanded ? '收起原文' : '查看原文' }}
            </n-button>
            <n-button size="small" secondary @click="emit('open-directory')">
              <template #icon><FolderOpen :size="14" :stroke-width="1.8" /></template>
              打开球壳目录
            </n-button>
            <n-button
              v-if="activeAsset"
              size="small"
              type="error"
              secondary
              @click="emit('delete', activeAsset)"
            >
              <template #icon><Trash2 :size="14" :stroke-width="1.8" /></template>
              删除球壳
            </n-button>
          </div>
        </div>
      </template>
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped lang="scss">
.shell-drawer-head {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
}

.shell-head-row {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 8px;
}

.shell-head-title {
  overflow: hidden;
  color: var(--ds-text-primary);
  font-size: 15px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.shell-kind-tag {
  flex-shrink: 0;
  padding: 1px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-active-bg);
  color: var(--ds-brand);
  font-size: 11px;
  font-weight: 500;
}

.shell-version {
  flex-shrink: 0;
  color: var(--ds-text-muted);
  font-size: 11px;
  font-weight: 400;
}

.shell-head-summary {
  margin: 0;
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 12px;
  font-weight: 400;
  font-variant-numeric: tabular-nums;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.shell-drawer-body {
  display: flex;
  flex: 1;
  min-height: 0;
  flex-direction: column;
  overflow: hidden;
}

.shell-stage-wrap {
  position: relative;
  flex: 1;
  min-height: 0;
  overflow: hidden;
  background: var(--ds-bg-panel);
}

.shell-stage-state {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 24px;
  color: var(--ds-text-muted);
  font-size: 12.5px;
  text-align: center;

  &.is-error {
    color: var(--ds-error);

    strong {
      font-size: 13.5px;
    }

    span {
      max-width: 28rem;
      color: var(--ds-text-secondary);
    }
  }
}

// 可折叠 DYBP 原文区（1px 细分隔线，无套框）
.shell-code-panel {
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  border-top: 1px solid var(--ds-border-subtle);
  background: var(--ds-bg-shell);
}

.shell-code-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.shell-code-bar-left {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ds-text-secondary);
  font-size: 12px;
  font-weight: 500;
}

.shell-code-len {
  color: var(--ds-text-muted);
  font-size: 11px;
  font-weight: 400;
}

.shell-code-bar-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.shell-code-pre {
  max-height: 164px;
  margin: 0;
  overflow: auto;
  padding: 10px 14px;
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
}

.shell-drawer-footer {
  display: flex;
  width: 100%;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.shell-footer-meta {
  min-width: 0;
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.shell-footer-actions {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}
</style>
