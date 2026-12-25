<script setup lang="ts">
import {CheckCircle2, ExternalLink, Heart, X} from '@lucide/vue'
import {computed} from 'vue'
import {modDependence} from '../../../../wailsjs/go/models'
import {BrowserOpenURL} from '../../../../wailsjs/runtime/runtime'
import type {MarketCategory, ModMetaItem} from '../../../types/market'
import ModCategoryVote from './mod-category-vote.vue'

// =============== 模组详情弹窗 ===============
// 说明：沿用原版 pack-dialog 的简洁平面结构，自然融入中文分类归属与来源说明、跨版本点赞与平面分隔的社区分类投票建议。
// 边界：旧版服务器（marketUnsupported）平滑隐藏社区点赞与分类投票区，不影响原安装与卸载流程。

const props = withDefaults(defineProps<{
  show: boolean
  pack?: modDependence.RemoteModPackageDTO
  installed: boolean
  installing: boolean
  conflicted: boolean
  operationBusy: boolean
  canInstall: boolean
  installDisabledText?: string
  translatedTitle?: string
  translatedDescription?: string
  translationStatus?: string
  categories?: readonly MarketCategory[]
  allModCategories?: readonly MarketCategory[]
  meta?: ModMetaItem
  voteThreshold?: number
  actionBusy?: boolean
  marketUnsupported?: boolean
  loggedIn?: boolean
}>(), {
  categories: () => [],
  allModCategories: () => [],
  voteThreshold: 3,
  actionBusy: false,
  marketUnsupported: false,
  loggedIn: false,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'install', key: string): void
  (event: 'uninstall', key: string): void
  (event: 'repair', key: string): void
  (event: 'retry-translation'): void
  (event: 'toggle-like'): void
  (event: 'vote-categories', categoryIds: number[]): void
}>()

const title = computed(() => props.translatedTitle || props.pack?.displayName || '')
const description = computed(() => props.translatedDescription || props.pack?.description || '暂无模组说明。')
const dependencies = computed(() => props.pack?.dependencies ?? [])
const displayComponents = computed(() => {
  if (!props.pack) return []
  return [
    {
      key: props.pack.key,
      displayName: props.pack.displayName || props.pack.name,
      name: props.pack.name,
      version: props.pack.version,
      description: description.value,
    },
    ...dependencies.value,
  ]
})

const packageSizeText = computed(() => formatPackageSize(props.pack?.packageSize ?? 0))
const installButtonDisabled = computed(() => props.installing || props.operationBusy || !props.canInstall)
const installButtonText = computed(() => {
  if (props.installing) return props.installed ? '卸载中' : '安装中'
  if (!props.canInstall) return '无法安装'
  return props.installed ? '重新安装' : '一键安装'
})

// =============== 分类来源与点赞信息 ===============
const categorySourceInfo = computed<{label: string; tone: 'locked' | 'voted' | 'auto'}>(() => {
  if (props.meta?.locked || props.meta?.categorySource === 'locked') {
    return {label: '官方锁定', tone: 'locked'}
  }
  if (props.meta?.categorySource === 'voted' && (props.meta.categoryIds?.length ?? 0) > 0) {
    return {label: '社区投票', tone: 'voted'}
  }
  const counts = props.meta?.voteCounts ?? {}
  const threshold = props.voteThreshold > 0 ? props.voteThreshold : 3
  if (Object.values(counts).some((c) => Number(c) >= threshold)) {
    return {label: '社区投票', tone: 'voted'}
  }
  return {label: '自动映射', tone: 'auto'}
})

const likeCount = computed(() => props.meta?.likeCount ?? 0)
const likedByMe = computed(() => Boolean(props.meta?.likedByMe))

const formatPackageSize = (sizeInBytes: number): string => {
  if (!Number.isFinite(sizeInBytes) || sizeInBytes <= 0) {
    return '0 MB'
  }
  return `${(sizeInBytes / 1024 / 1024).toFixed(2)} MB`
}

const sourceUrl = computed(() => props.pack?.packageUrl || props.pack?.downloadUrl || '')
const openSource = (): void => {
  if (sourceUrl.value) {
    BrowserOpenURL(sourceUrl.value)
  }
}

const handleInstall = (): void => {
  if (!props.pack || installButtonDisabled.value) return
  emit('install', props.pack.key)
  emit('update:show', false)
}

const handleUninstall = (): void => {
  if (!props.pack || props.installing || props.operationBusy) return
  emit('uninstall', props.pack.key)
  emit('update:show', false)
}

// 已装登记与待决任务可以并存，详情先提交冲突处理意图。
const handleRepair = (): void => {
  if (!props.pack || props.operationBusy || !props.conflicted) return
  emit('update:show', false)
  emit('repair', props.pack.key)
}
</script>

<template>
  <!-- ~ Thunderstore 模组详情弹窗 -->
  <!-- * 说明：保留原版简洁弹窗骨架，增加去胶囊化的分类说明与点赞按钮，下方平面分隔承接分类投票建议与组件清单 -->
  <!-- * 交互：支持一键点赞、分类投票建议、打开外部主页及安装卸载 -->
  <!-- * 依赖：依赖 RemoteModPackageDTO、ModMetaItem 与已启用中文模组分类 -->
  <!-- * 边界：旧版服务器平滑隐藏社区点赞与分类投票区 -->
  <n-modal :show="show" @update:show="$emit('update:show', $event)">
    <n-card class="w-[45rem] max-w-[calc(100vw-2rem)]" :title="title" :bordered="false" role="dialog" aria-modal="true">
      <template #header-extra>
        <n-button quaternary circle size="small" title="关闭" @click="$emit('update:show', false)">
          <template #icon>
            <X :size="16" :stroke-width="1.8" />
          </template>
        </n-button>
      </template>

      <div v-if="pack" class="pack-dialog-body">
        <!-- ~ 分类与点赞轻摘要行 -->
        <div v-if="!marketUnsupported" class="pack-dialog-community-row">
          <div class="pack-dialog-categories">
            <i class="pack-dialog-cat-mark" aria-hidden="true" />
            <span class="pack-dialog-cat-names">
              {{ categories.length > 0 ? categories.map((cat) => cat.name).join(' · ') : '未分类' }}
            </span>
            <span class="pack-dialog-source-text" :class="`is-${categorySourceInfo.tone}`">
              {{ categorySourceInfo.label }}
            </span>
          </div>

          <button
            type="button"
            class="pack-dialog-like-btn"
            :class="{'is-liked': likedByMe}"
            :disabled="actionBusy"
            :aria-pressed="likedByMe"
            @click="$emit('toggle-like')"
          >
            <Heart
              :size="13.5"
              :stroke-width="2"
              class="pack-dialog-like-icon"
              :fill="likedByMe ? 'currentColor' : 'none'"
              aria-hidden="true"
            />
            <span>{{ likedByMe ? '已赞' : '点赞' }}</span>
            <em class="type-display">{{ likeCount.toLocaleString('zh-CN') }}</em>
          </button>
        </div>

        <p class="pack-dialog-desc mb-4 text-sm leading-6">{{ description }}</p>
        <p v-if="translationStatus === 'loading'" class="pack-dialog-muted mb-3 text-xs" role="status">正在翻译…</p>
        <div v-else-if="translationStatus === 'error'" class="mb-3 flex items-center gap-2 text-xs">
          <span class="pack-dialog-muted">翻译暂不可用，已显示原文。</span>
          <n-button text size="tiny" @click="$emit('retry-translation')">重试翻译</n-button>
        </div>

        <div class="mb-4 grid grid-cols-2 gap-3 text-xs sm:grid-cols-4">
          <div class="pack-dialog-stat px-3 py-2">
            <p class="pack-dialog-muted">版本</p>
            <p class="mt-1 truncate font-medium pack-dialog-strong type-mono">{{ pack.version || '未知' }}</p>
          </div>
          <div class="pack-dialog-stat px-3 py-2">
            <p class="pack-dialog-muted">作者</p>
            <p class="mt-1 truncate font-medium pack-dialog-strong">{{ pack.author || '未知' }}</p>
          </div>
          <div class="pack-dialog-stat px-3 py-2">
            <p class="pack-dialog-muted">当前版本下载</p>
            <p class="mt-1 truncate font-medium pack-dialog-strong type-display">{{ (pack.downloadCount || 0).toLocaleString('zh-CN') }}</p>
          </div>
          <div class="pack-dialog-stat px-3 py-2">
            <p class="pack-dialog-muted">大小</p>
            <p class="mt-1 truncate font-medium pack-dialog-strong type-display">{{ packageSizeText }}</p>
          </div>
        </div>

        <!-- ~ 模组分类投票建议（平面分隔） -->
        <ModCategoryVote
          v-if="!marketUnsupported && allModCategories.length > 0"
          :categories="allModCategories"
          :meta="meta"
          :vote-threshold="voteThreshold"
          :busy="actionBusy"
          :logged-in="loggedIn"
          @submit="$emit('vote-categories', $event)"
        />

        <div class="pack-dialog-muted mb-2.5 text-sm">包含 {{ displayComponents.length }} 个模组组件</div>
        <div class="pack-dialog-list max-h-[30vh] overflow-auto">
          <div
            v-for="mod in displayComponents"
            :key="mod.key || mod.name"
            class="pack-dialog-row grid grid-cols-[minmax(10rem,14rem)_1fr] gap-4 px-1 py-2.5"
          >
            <div class="min-w-0">
              <p class="truncate text-sm font-semibold pack-dialog-strong">{{ mod.displayName || mod.name || '未知模组' }}</p>
              <p class="pack-dialog-muted mt-0.5 text-xs type-mono">{{ mod.version || '未知版本' }}</p>
            </div>
            <p class="pack-dialog-desc text-sm leading-6">{{ mod.description || '暂无说明。' }}</p>
          </div>
          <div v-if="displayComponents.length === 0" class="pack-dialog-muted px-1 py-5 text-sm">
            该模组暂未返回组件明细。
          </div>
        </div>
      </div>

      <template #footer>
        <div class="flex items-center justify-between gap-4">
          <n-button v-if="sourceUrl" text size="tiny" class="min-w-0" @click="openSource">
            <template #icon>
              <ExternalLink :size="13" :stroke-width="1.8" />
            </template>
            {{ pack?.source || '查看来源' }}
          </n-button>
          <p v-else class="pack-dialog-muted text-xs">{{ pack?.source || '暂无来源链接' }}</p>
          <div class="flex items-center gap-3">
            <p
              v-if="!canInstall && !conflicted"
              class="pack-dialog-warning max-w-[18rem] text-right text-xs leading-5"
            >
              {{ installDisabledText || '需要优先安装 BepInEx。' }}
            </p>
            <n-button v-if="installed" type="error" secondary :loading="installing" :disabled="operationBusy" @click="handleUninstall">
              卸载
            </n-button>
            <n-button v-if="conflicted" type="primary" :disabled="operationBusy" @click="handleRepair">
              处理冲突
            </n-button>
            <n-button v-else type="primary" :loading="installing" :disabled="installButtonDisabled" @click="handleInstall">
              <template v-if="installed" #icon>
                <CheckCircle2 :size="16" :stroke-width="1.8" />
              </template>
              {{ installButtonText }}
            </n-button>
          </div>
        </div>
      </template>
    </n-card>
  </n-modal>
</template>

<style scoped lang="scss">
.pack-dialog-body {
  max-height: 70vh;
  overflow-y: auto;
  padding-right: 2px;
}

.pack-dialog-community-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 12px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--ds-border-subtle);
}

.pack-dialog-categories {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
}

.pack-dialog-cat-mark {
  width: 2px;
  height: 11px;
  border-radius: 1px;
  background: var(--ds-brand);
}

.pack-dialog-cat-names {
  color: var(--ds-text-primary);
  font-weight: 500;
}

.pack-dialog-source-text {
  color: var(--ds-text-muted);
  font-size: 11.5px;

  &::before {
    content: '·';
    margin-right: 6px;
    opacity: 0.65;
  }

  &.is-locked {
    color: var(--ds-warning);
  }

  &.is-voted {
    color: var(--ds-success);
  }
}

.pack-dialog-like-btn {
  display: inline-flex;
  height: 28px;
  flex-shrink: 0;
  align-items: center;
  gap: 6px;
  padding: 0 10px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition:
    border-color 140ms ease,
    background-color 140ms ease,
    color 140ms ease;

  em {
    font-style: normal;
    font-weight: 600;
  }

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-hover-bg);
    color: var(--ds-text-primary);
  }

  &.is-liked {
    border-color: var(--ds-warning-border);
    color: var(--ds-text-primary);

    .pack-dialog-like-icon {
      color: var(--ds-warning);
    }
  }

  &:disabled {
    cursor: wait;
    opacity: 0.6;
  }
}

.pack-dialog-desc {
  color: var(--ds-text-secondary);
}

.pack-dialog-muted {
  color: var(--ds-text-muted);
}

.pack-dialog-strong {
  color: var(--ds-text-primary);
}

.pack-dialog-warning {
  color: var(--ds-warning);
}

.pack-dialog-stat {
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.pack-dialog-list {
  border-block: 1px solid var(--ds-border-default);
}

.pack-dialog-row + .pack-dialog-row {
  border-top: 1px solid var(--ds-border-subtle);
}
</style>
