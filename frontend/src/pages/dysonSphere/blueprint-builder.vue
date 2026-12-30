<script setup lang="ts">
import {NButton, useDialog} from 'naive-ui'
import {computed, h, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch} from 'vue'
import {useRoute, useRouter} from 'vue-router'
import BuilderWorkspace from '../../components/dysonSphere/builder/workspace.vue'
import type {BuilderHostHooks, ReplaceDraftDecision} from '../../composables/dysonSphere/useBuilderLibrary'
import {claimDomFileDrop, retainWailsFileDrop} from '../../services/wails-file-drop'
import {
  blueprintBuilderImportRevision,
  consumeBlueprintBuilderRequest,
  peekBlueprintBuilderRequest,
  requestBlueprintLibrary,
} from '../services/dysonSphere/blueprint-navigation'

// =============== 戴森球 · 蓝图建造 ===============
// 说明：作为盒子内的正式路由页承接跨页蓝图交接、原生确认弹窗、盒子蓝图库跳转与 Wails 文件拖放。
// 边界：KeepAlive 缓存保留视角与撤销栈；离页时释放 Wails 拖放占用并取消未决宿主弹窗。
definePage({meta: {layout: 'main', title: '蓝图建造', keepAlive: true, fullBleed: true, pageTransition: 'fade'}})

const route = useRoute()
const router = useRouter()
const dialog = useDialog()
const workspaceRef = ref<InstanceType<typeof BuilderWorkspace> | null>(null)

let releaseWailsDrop: (() => void) | null = null
let activePrompt: {cancel: () => void; destroy: () => void} | null = null
let handoffInFlight = false
let lastQueryItemId = ''

const closeActivePrompt = (): void => {
  const prompt = activePrompt
  activePrompt = null
  if (!prompt) return
  prompt.cancel()
  prompt.destroy()
}

// =============== 宿主确认与导航钩子 ===============
const hostHooks: BuilderHostHooks = {
  confirmReplaceDraft: (currentName, incomingName) =>
    new Promise<ReplaceDraftDecision>((resolve) => {
      closeActivePrompt()
      let settled = false
      const finish = (decision: ReplaceDraftDecision): void => {
        if (settled) return
        settled = true
        activePrompt = null
        resolve(decision)
      }
      const instance = dialog.warning({
        title: '替换当前蓝图工程',
        content: `当前工程「${currentName}」有未保存修改。打开「${incomingName}」前，是否先在本机存档保留当前版本？`,
        closable: true,
        maskClosable: true,
        action: () =>
          h(
            'div',
            {style: 'display: flex; justify-content: flex-end; gap: 8px; width: 100%;'},
            [
              h(
                NButton,
                {
                  size: 'small',
                  quaternary: true,
                  onClick: () => {
                    finish('cancel')
                    instance.destroy()
                  },
                },
                {default: () => '取消'},
              ),
              h(
                NButton,
                {
                  size: 'small',
                  type: 'warning',
                  secondary: true,
                  onClick: () => {
                    finish('discard-and-open')
                    instance.destroy()
                  },
                },
                {default: () => '放弃改动并打开'},
              ),
              h(
                NButton,
                {
                  size: 'small',
                  type: 'primary',
                  onClick: () => {
                    finish('save-and-open')
                    instance.destroy()
                  },
                },
                {default: () => '保存版本并打开'},
              ),
            ],
          ),
        onClose: () => finish('cancel'),
        onEsc: () => finish('cancel'),
        onMaskClick: () => finish('cancel'),
        onAfterLeave: () => finish('cancel'),
      })
      activePrompt = {
        cancel: () => finish('cancel'),
        destroy: () => instance.destroy(),
      }
    }),
  confirmEnableSavedBlueprint: (name) =>
    new Promise<boolean>((resolve) => {
      closeActivePrompt()
      let settled = false
      const finish = (confirmed: boolean): void => {
        if (settled) return
        settled = true
        activePrompt = null
        resolve(confirmed)
      }
      const instance = dialog.success({
        title: '已存入蓝图库',
        content: `是否立即启用蓝图「${name}」？启用后会同步到游戏蓝图目录，并覆盖同名蓝图。`,
        positiveText: '立即启用',
        negativeText: '暂不启用',
        onPositiveClick: () => finish(true),
        onNegativeClick: () => finish(false),
        onClose: () => finish(false),
        onEsc: () => finish(false),
        onMaskClick: () => finish(false),
        onAfterLeave: () => finish(false),
      })
      activePrompt = {
        cancel: () => finish(false),
        destroy: () => instance.destroy(),
      }
    }),
  openBoxLibraryPage: () => {
    workspaceRef.value?.exitImmersive()
    requestBlueprintLibrary()
    void router.push('/dysonSphere/environment')
  },
  claimFileDrop: (event, onFile) =>
    claimDomFileDrop(event, (payload) => {
      onFile(payload.files[0], payload.paths)
    }),
}

// =============== 跨页蓝图交接消费 ===============
// 说明：等待球面画布与图鉴就绪且页面处于激活态后，按序消费内存交接或路由短标识 itemId。
const routeItemId = computed(() => {
  if (route.path !== '/dysonSphere/blueprint-builder') return ''
  return typeof route.query.itemId === 'string' ? route.query.itemId.trim() : ''
})

const workspaceReady = computed(() => Boolean(workspaceRef.value?.ready && workspaceRef.value?.active))

const consumeIncomingBlueprint = async (): Promise<void> => {
  const ws = workspaceRef.value
  if (!ws || !ws.ready || !ws.active || handoffInFlight) return

  const pending = peekBlueprintBuilderRequest()
  if (pending) {
    const request = consumeBlueprintBuilderRequest(pending.token)
    if (!request) return
    handoffInFlight = true
    try {
      if (request.kind === 'code' && request.code) {
        await ws.openExternalCode(request.code, {
          name: request.name,
          source: request.source,
          confirmDirty: true,
        })
      } else if (request.kind === 'library-item' && request.itemId) {
        await ws.openBoxBlueprint(request.itemId, {
          name: request.name,
          parentId: request.parentId,
          source: 'environment',
          confirmDirty: true,
        })
      }
    } finally {
      handoffInFlight = false
      // 若本次处理期间又有新的跨页送入，立即接续消费最新一条。
      if (peekBlueprintBuilderRequest()) void consumeIncomingBlueprint()
    }
    return
  }

  const queryItemId = routeItemId.value
  if (queryItemId && queryItemId !== lastQueryItemId) {
    lastQueryItemId = queryItemId
    handoffInFlight = true
    try {
      const nextQuery = {...route.query}
      delete nextQuery.itemId
      await router.replace({path: route.path, query: nextQuery}).catch(() => undefined)
      await ws.openBoxBlueprint(queryItemId, {source: 'environment', confirmDirty: true})
    } finally {
      handoffInFlight = false
      lastQueryItemId = ''
    }
  }
}

watch([workspaceReady, blueprintBuilderImportRevision, routeItemId], () => {
  if (workspaceReady.value) void consumeIncomingBlueprint()
}, {immediate: true})

// =============== Wails 文件拖放生命周期 ===============
const attachWailsDrop = (): void => {
  if (!releaseWailsDrop) releaseWailsDrop = retainWailsFileDrop()
}
const detachWailsDrop = (): void => {
  releaseWailsDrop?.()
  releaseWailsDrop = null
}

onMounted(() => {
  attachWailsDrop()
})
onActivated(() => {
  attachWailsDrop()
  if (workspaceReady.value) void consumeIncomingBlueprint()
})
onDeactivated(() => {
  detachWailsDrop()
  closeActivePrompt()
})
onBeforeUnmount(() => {
  detachWailsDrop()
  closeActivePrompt()
})
</script>

<template>
  <!-- ~ 独立建造页面 -->
  <!-- * 说明：在盒子主框架内承载球面蓝图建造工作区，支持从量化与资源库跨页载入蓝图 -->
  <!-- * 交互：可通过沉浸按钮或 view=game 路由参数展开画布；支持系统文件拖放与盒子蓝图库双向读写 -->
  <!-- * 依赖：BuilderWorkspace、blueprint-navigation 跨页交接与 wails-file-drop 拖放桥接 -->
  <BuilderWorkspace ref="workspaceRef" :immersive="route.query.view === 'game'" :host="hostHooks" />
</template>
