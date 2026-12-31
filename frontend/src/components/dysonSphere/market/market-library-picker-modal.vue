<script setup lang="ts">
import {AlertCircle, FileCode2, FolderArchive, Search, X} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {LibraryCandidate, ResourceType} from '../../../types/market'
import {formatErrorMessage, formatFileSize} from '../../../utils/format'
import OrbitalLoader from '../../common/orbital-loader.vue'
import {resourceTypeMeta} from './market-helpers'

// =============== 本机资源库一键挑选弹窗（严格 5 类） ===============
// 说明：列出盒子本机资源库或游戏目录中符合当前发布类型的模组、蓝图/蓝图文件夹、存档、机甲或球壳，点选即填充路径与默认标题。
// 边界：目录型条目上传时由客户端后端自动临时打包为 ZIP，不向服务端上传本机绝对路径。

const props = withDefaults(defineProps<{
  readonly show: boolean
  readonly resourceType: ResourceType
  readonly candidates: readonly LibraryCandidate[]
  readonly loading: boolean
  readonly error?: unknown
}>(), {
  loading: false,
})

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'select', candidate: LibraryCandidate): void
}>()

const keyword = ref('')
const typeMeta = computed(() => resourceTypeMeta(props.resourceType))

watch(() => props.show, (open) => {
  if (open) keyword.value = ''
})

const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return props.candidates
  return props.candidates.filter((item) =>
    item.name.toLowerCase().includes(q) || item.path.toLowerCase().includes(q),
  )
})

const emptyHint = computed(() => {
  switch (props.resourceType) {
    case 'mod':
      return '本机模组库中暂无可打包的模组目录，也可直接从电脑选择 .zip 模组包。'
    case 'blueprint':
      return '本机蓝图库中暂无 .txt 蓝图或蓝图文件夹，请先在「资源 → 蓝图」导入或同步。'
    case 'save':
      return '未在游戏存档目录扫描到 .dsv 存档，请确认游戏存档目录已正确配置。'
    case 'mecha':
      return '未在本机机甲目录扫描到 .mecha 文件，可先在「资源 → 机甲」导入或配置目录。'
    case 'shell':
      return '本机球壳库中暂无 .txt 球壳文件，可先在「资源 → 球壳」导入或直接粘贴 DYBP: 球壳码。'
  }
})
</script>

<template>
  <!-- ~ 本机资源库快选弹窗 -->
  <!-- * 说明：从盒子本机 5 类资源库快速选取待上传文件或目录 -->
  <!-- * 交互：支持关键词即时筛选，点击任意条目自动回填上传表单并关闭弹窗 -->
  <!-- * 依赖：依赖 useResourceMarket 暴露的 libraryCandidates 与 selectCandidate -->
  <!-- * 边界：扫描失败或空库时展示具体引导，不阻断从电脑选文件上传 -->
  <n-modal :show="show" @update:show="emit('update:show', $event)">
    <n-card
      class="market-library-modal"
      :bordered="false"
      role="dialog"
      aria-modal="true"
      :title="`从本机资源库挑选 · ${typeMeta.label}`"
    >
      <template #header-extra>
        <n-button quaternary circle size="small" title="关闭" @click="emit('update:show', false)">
          <template #icon><X :size="16" :stroke-width="1.8" /></template>
        </n-button>
      </template>

      <div class="library-picker-body">
        <div class="library-picker-bar">
          <n-input
            v-model:value="keyword"
            size="small"
            clearable
            placeholder="按名称或路径筛选本机资源"
            :input-props="{spellcheck: false, autocomplete: 'off'}"
          >
            <template #prefix><Search :size="14" :stroke-width="1.8" /></template>
          </n-input>
          <span class="library-picker-count">
            共 <em class="type-display">{{ filtered.length }}</em> 项
          </span>
        </div>

        <div v-if="loading && candidates.length === 0" class="library-picker-state">
          <OrbitalLoader size="sm" label="正在扫描本机资源库…" />
        </div>

        <div v-else-if="error && candidates.length === 0" class="library-picker-state is-error" role="alert">
          <AlertCircle :size="20" />
          <span>{{ formatErrorMessage(error) }}</span>
        </div>

        <div v-else-if="filtered.length === 0" class="library-picker-state">
          <span>{{ keyword.trim() ? '没有匹配的本机条目。' : emptyHint }}</span>
        </div>

        <div v-else class="library-picker-list">
          <button
            v-for="item in filtered"
            :key="item.path"
            type="button"
            class="library-candidate-row"
            @click="emit('select', item)"
          >
            <span class="library-candidate-icon" aria-hidden="true">
              <FolderArchive v-if="item.directory" :size="17" :stroke-width="1.8" />
              <FileCode2 v-else :size="17" :stroke-width="1.8" />
            </span>
            <span class="library-candidate-main">
              <strong class="library-candidate-name" :title="item.name">{{ item.name }}</strong>
              <span class="library-candidate-path type-mono" :title="item.path">{{ item.path }}</span>
            </span>
            <span class="library-candidate-right">
              <span v-if="item.directory" class="library-candidate-dir-tag">目录自动打包 ZIP</span>
              <span class="library-candidate-size type-mono">{{ formatFileSize(item.size) }}</span>
            </span>
          </button>
        </div>
      </div>
    </n-card>
  </n-modal>
</template>

<style scoped lang="scss">
.market-library-modal {
  width: min(92vw, 620px);
}

.library-picker-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.library-picker-bar {
  display: flex;
  align-items: center;
  gap: 10px;
}

.library-picker-count {
  flex-shrink: 0;
  color: var(--ds-text-muted);
  font-size: 12px;

  em {
    font-style: normal;
    color: var(--ds-text-primary);
    font-weight: 600;
  }
}

.library-picker-state {
  display: flex;
  min-height: 160px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 20px;
  color: var(--ds-text-muted);
  font-size: 12.5px;
  text-align: center;
  line-height: 1.65;

  &.is-error {
    color: var(--ds-error);
  }
}

.library-picker-list {
  display: flex;
  max-height: 52vh;
  flex-direction: column;
  overflow-y: auto;
  border-top: 1px solid var(--ds-border-subtle);
}

.library-candidate-row {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 10px;
  padding: 9px 6px;
  border: none;
  border-bottom: 1px solid var(--ds-border-subtle);
  background: transparent;
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;
  transition: background-color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
  }
}

.library-candidate-icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex-shrink: 0;
  place-items: center;
  color: var(--ds-text-muted);
}

.library-candidate-main {
  display: flex;
  min-width: 0;
  flex: 1;
  flex-direction: column;
  gap: 2px;
}

.library-candidate-name {
  font-size: 13px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.library-candidate-path {
  color: var(--ds-text-muted);
  font-size: 11px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.library-candidate-right {
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
}

.library-candidate-dir-tag {
  color: var(--ds-brand);
  font-size: 10.5px;
}

.library-candidate-size {
  color: var(--ds-text-muted);
  font-size: 11px;
}
</style>
