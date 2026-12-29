<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {ArrowLeft, Eye, Monitor, PanelLeft} from '@lucide/vue'
import {actionLabels, byModule, homePage} from '../../services/theme/catalog'
import {previewDocument, previewModule} from '../../services/theme/starter'
import type {MediaScope, Target, Theme} from '../../services/theme/types'
import ThemeStage from './ThemeStage.vue'

// =============== 安全的交互预览 ===============
// 不连接真实应用的路由和业务服务。修改页面与尺寸只影响这个预览视口。
const props = defineProps<{theme: Theme; media: MediaScope; initial?: string; visit?: Target; version?: string}>()
const emit = defineEmits<{back: []}>()
const current = ref(props.initial || homePage(props.theme)?.id)
const visiting = ref(props.visit && previewModule(props.visit))
const displayed = computed(() => visiting.value ? previewDocument(props.theme, visiting.value) : props.theme)
const narrow = ref(false)
const hint = ref('')
const options = computed(() => props.theme.pages?.map(page => ({label: page.title, value: page.id})) ?? [])
watch(() => props.theme, theme => { current.value = homePage(theme)?.id; hint.value = ''; visiting.value = undefined })
function showPage(id?: string) {
  current.value = id
  visiting.value = undefined
  hint.value = ''
}
function simulate(to: Target) {
  if (to.page) { showPage(to.page); return }
  const module = previewModule(to)
  if (module) { visiting.value = module; hint.value = ''; return }
  const label = to.action ? actionLabels[to.action] : byModule.get(to.route ?? '')?.label
  hint.value = '预览 · ' + (label || '快捷操作') + '，不会执行实际操作'
}
</script>

<template>
  <!-- ~ 标题和操作位于预览之外，不受主题影响 -->
  <section class="preview">
    <div class="preview-bar">
      <button class="back" @click="emit('back')"><ArrowLeft :size="16" />返回</button>
      <Eye :size="16" /><strong>{{ theme.name || '未命名主题' }}</strong>
      <n-select v-if="options.length" :value="visiting ? null : current" :placeholder="visiting?.label" size="small"
        :options="options" style="width:168px" @update:value="showPage" />
      <span class="fill" />
      <button class="width" :class="{active: !narrow}" title="适应预览窗口" @click="narrow = false"><Monitor :size="16" />适应</button>
      <button class="width" :class="{active: narrow}" title="窄屏预览" @click="narrow = true"><PanelLeft :size="16" />窄屏</button>
    </div>
    <div class="preview-well">
      <div class="preview-page" :class="{narrow}">
        <ThemeStage mode="preview" :theme="displayed" :version="version" :media="media" :page-id="visiting ? displayed.home : current" @target="simulate" @notice="hint = $event" />
      </div>
    </div>
    <div class="preview-hint" role="status">
      <span>{{ hint || (visiting ? '正在预览官方页面「' + visiting.label + '」，这里只展示示例数据。' : '可以试点导航和搜索。列表使用示例数据，操作不会影响盒子。') }}</span>
      <slot />
    </div>
  </section>
</template>
<style scoped lang="scss">
.preview { display: flex; flex-direction: column; width: 100%; height: 100%; min-height: 0; container-type: inline-size; }
.preview-bar, .preview-hint, button { display: flex; align-items: center; gap: 8px; }
.preview-bar, .preview-hint { padding: 11px 20px; color: var(--ds-text-secondary); font-size: 13px; flex: none; }
.preview-bar { border-bottom: 1px solid var(--ds-border-default); }
.preview-bar strong { font-weight: 600; font-size: 14px; color: var(--ds-text-primary); margin-right: 14px; max-width: 30%; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.preview-hint { justify-content: space-between; min-height: 50px; border-top: 1px solid var(--ds-border-default); }
button { padding: 6px 9px; cursor: pointer; white-space: nowrap; border-radius: 3px; &:hover, &.active { color: var(--ds-brand); background: var(--ds-hover-bg); } }
.back { margin-right: 14px; }
.fill { flex: 1; }
.preview-well {
  background: var(--ds-bg-app); flex: 1; min-height: 0; padding: 14px; display: flex; justify-content: center;
  background-image: radial-gradient(var(--ds-border-default) .8px,transparent 1px); background-size: 12px 12px;
}
.preview-page { width: 100%; min-width: 0; box-shadow: 0 4px 18px #0002; outline: 1px solid var(--ds-border-default); &.narrow { width: min(700px,100%); } }
@container (max-width: 640px) {
  .preview-bar, .preview-hint { padding: 6px 10px; gap: 6px; font-size: 12px; }
  .preview-bar strong { max-width: 20%; margin: 0; }
  .preview-bar > svg, .width > svg { display: none; }
  .preview-bar :deep(.n-select) { min-width: 0; }
  .preview-hint > span { max-height: 44px; overflow: auto; }
  .back, .width { padding-inline: 4px; margin: 0; }
  .preview-well { padding: 6px; }
}
</style>
