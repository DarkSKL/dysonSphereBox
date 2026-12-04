<script setup lang="ts">
import {computed, onMounted, ref, watch} from 'vue'
import {darkTheme, NButton, NCheckbox, NConfigProvider, type GlobalThemeOverrides} from 'naive-ui'
import {Download, DraftingCompass, FileUp, Moon, RotateCcw, Sun} from '@lucide/vue'
import type {FloorplanLayer} from '../src'
import {samples} from './samples'
import {usePlayground} from './usePlayground'

// =============== 工作区输入与预览 ===============
const {draft, source, scene, preview, settings, layers, dirty, busy, reading, analyzing, exporting, canExport,
  problem, changeDraft, applyDraft, loadSample, loadFile, resetSettings, download} = usePlayground()
const fileInput = ref<HTMLInputElement | null>(null)
const codeInput = ref<HTMLTextAreaElement | null>(null)
const canvasHost = ref<HTMLDivElement | null>(null)
const fit = ref(true)
const naiveTheme = computed(() => settings.theme === 'dark' ? darkTheme : null)
const controlsTheme = computed<GlobalThemeOverrides>(() => settings.theme === 'dark'
  ? {common: {
      primaryColor: '#4cc2ff', primaryColorHover: '#7dd4ff', primaryColorPressed: '#2a9be6', primaryColorSuppl: '#4cc2ff',
      borderRadius: '4px', fontFamily: 'var(--ds-font-ui)',
    }}
  : {common: {
      primaryColor: '#1c1c1e', primaryColorHover: '#3a3a3d', primaryColorPressed: '#000000', primaryColorSuppl: '#3a3a3d',
      borderRadius: '4px', fontFamily: 'var(--ds-font-ui)',
    }})
const layerChoices: {key: FloorplanLayer; name: string}[] = [
  {key: 'buildings', name: '建筑'}, {key: 'directions', name: '方向箭头'},
  {key: 'belts', name: '传送带'}, {key: 'sorters', name: '分拣器'},
  {key: 'stations', name: '物流塔编号'}, {key: 'product', name: '产物路线'},
  {key: 'emptyRects', name: '空白区域'}, {key: 'footprints', name: '建造盒轮廓'}, {key: 'grid', name: '坐标网格'},
]
const currentSample = computed(() => dirty.value ? '' : source.value?.sample ?? '')
const status = computed(() => reading.value ? '正在读取编码…' : analyzing.value ? '正在解析蓝图…' : busy.value ? '正在绘制…' : '')
watch([canvasHost, preview], ([host, current]) => {
  if (host && current) host.replaceChildren(current.canvas)
}, {flush: 'post'})

function importFile(e: Event) {
  const input = e.currentTarget as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) void loadFile(file)
}
function clearDraft() {
  changeDraft('')
  codeInput.value?.focus()
}
onMounted(() => {
  const key = new URLSearchParams(location.search).get('file')
  void loadSample(samples.find(s => s.key === key)?.key ?? 'matrix')
})
</script>

<template>
  <NConfigProvider :theme="naiveTheme" :theme-overrides="controlsTheme" class="playground">
    <!-- 工具栏：支持切换日夜成图主题，导出按钮使用屏幕里已成功生成的同一张画布。 -->
    <header class="topbar">
      <div class="heading"><DraftingCompass :size="24" aria-hidden="true"/><h1>蓝图图表测试</h1></div>
      <div class="topbar-actions">
        <div class="scale-options" role="group" aria-label="图表日夜主题">
          <button type="button" :aria-pressed="settings.theme === 'light'" @click="settings.theme = 'light'">
            <Sun :size="13" aria-hidden="true"/>日间
          </button>
          <button type="button" :aria-pressed="settings.theme === 'dark'" @click="settings.theme = 'dark'">
            <Moon :size="13" aria-hidden="true"/>夜间
          </button>
        </div>
        <NButton :disabled="!canExport" :loading="exporting" @click="download">
          <template #icon><Download :size="16" aria-hidden="true"/></template>
          导出 PNG
        </NButton>
      </div>
    </header>

    <main class="workspace">
      <aside class="sidebar" aria-label="蓝图与绘图配置">
        <section class="panel input-panel" aria-labelledby="source-heading">
          <div class="section-heading">
            <h2 id="source-heading">蓝图输入</h2>
            <NButton text size="small" @click="fileInput?.click()">
              <template #icon><FileUp :size="15" aria-hidden="true"/></template>
              导入 TXT
            </NButton>
            <input ref="fileInput" type="file" accept=".txt,.dspbp,text/plain" aria-label="选择蓝图文本文件" hidden @change="importFile">
          </div>
          <label class="field" for="example">载入示例
            <select id="example" :value="currentSample" @change="loadSample(($event.target as HTMLSelectElement).value)">
              <option value="" disabled>选择内置蓝图</option>
              <option v-for="s in samples" :key="s.key" :value="s.key">{{ s.name }}</option>
            </select>
          </label>
          <div class="code-label"><label for="blueprint-code">蓝图编码</label>
            <button type="button" class="text-action" :disabled="!draft" @click="clearDraft">清空</button>
          </div>
          <textarea id="blueprint-code" ref="codeInput" class="code-input" :value="draft" spellcheck="false" autocapitalize="off"
            placeholder="粘贴以 BLUEPRINT: 开头的完整编码" aria-keyshortcuts="Control+Enter Meta+Enter"
            @input="changeDraft(($event.target as HTMLTextAreaElement).value)"
            @keydown.ctrl.enter.prevent="applyDraft" @keydown.meta.enter.prevent="applyDraft"></textarea>
          <div class="apply-row">
            <NButton type="primary" :disabled="!draft.trim()" @click="applyDraft">应用编码</NButton>
            <span>{{ dirty ? '编码有改动，待应用' : 'Ctrl + Enter' }}</span>
          </div>
        </section>

        <!-- 配置分组：显示项只重绘；口径和物品变化会重新分析当前已应用的编码。 -->
        <section class="panel settings-panel" aria-labelledby="settings-heading">
          <div class="section-heading">
            <h2 id="settings-heading">绘图配置</h2>
            <NButton text size="small" @click="resetSettings">
              <template #icon><RotateCcw :size="14" aria-hidden="true"/></template>
              恢复默认
            </NButton>
          </div>
          <div class="inventory-switch">
            <NCheckbox v-model:checked="settings.buildingList">附带建筑清单</NCheckbox>
            <span>预览和 PNG 同步</span>
          </div>
          <fieldset class="layer-fields">
            <legend>显示图层</legend>
            <div class="layer-grid">
              <NCheckbox v-for="layer in layerChoices" :key="layer.key" v-model:checked="layers[layer.key]">
                {{ layer.name }}
              </NCheckbox>
            </div>
          </fieldset>
          <label class="field" for="chart-title">图表标题
            <input id="chart-title" v-model="settings.title" placeholder="使用蓝图名称" type="text">
          </label>
          <div class="dimensions">
            <label class="field" for="chart-width">宽度 <span class="number-field">
              <input id="chart-width" v-model="settings.width" inputmode="numeric" placeholder="1440"><span>px</span>
            </span></label>
            <label class="field" for="chart-height">高度 <span class="number-field">
              <input id="chart-height" v-model="settings.height" inputmode="numeric" placeholder="自动"><span>px</span>
            </span></label>
          </div>
          <label class="field" for="occupancy">空白区域统计
            <select id="occupancy" v-model="settings.occupancy">
              <option value="production">按生产设备与物流塔占地</option>
              <option value="facilities">按全部固定建筑占地</option>
            </select>
          </label>
          <label class="field" for="item-id">高亮物品编号
            <input id="item-id" v-model="settings.itemId" inputmode="numeric" placeholder="自动识别">
          </label>
          <label v-if="(scene?.areas.length ?? 0) > 1" class="field" for="area-index">显示区域
            <select id="area-index" v-model="settings.area">
              <option value="">全部区域</option>
              <option v-for="a in scene?.areas" :key="a.index" :value="String(a.index)">Area {{ a.index }} · {{ a.width }} × {{ a.height }} 格</option>
            </select>
          </label>
        </section>
      </aside>

      <!-- 画布大小独立于视口缩放，切换原始尺寸可检查密集带路。 -->
      <section class="viewer" aria-label="蓝图俯视预览" :aria-busy="busy">
        <div class="viewer-bar">
          <div class="preview-heading"><h2>俯视预览</h2><span v-if="preview" class="source-name" :title="preview.label">{{ preview.label }}</span></div>
          <div class="scale-options" role="group" aria-label="预览缩放">
            <button type="button" :aria-pressed="fit" @click="fit = true">适应窗口</button>
            <button type="button" :aria-pressed="!fit" @click="fit = false">100%</button>
          </div>
        </div>
        <p v-if="problem" class="error" role="alert">{{ problem }}<span v-if="preview">当前保留上一次预览。</span></p>
        <div class="stage">
          <div ref="canvasHost" class="canvas-host" :class="{'fit': fit}" tabindex="0" aria-label="俯视画布"></div>
          <p v-if="!preview" class="placeholder">{{ busy ? '正在生成俯视图…' : '载入示例或应用蓝图编码以预览' }}</p>
        </div>
        <footer class="viewer-footer">
          <span role="status">{{ status || (preview ? `${preview.scene.stats.entities.toLocaleString('zh-CN')} 个实体 · ${preview.scene.areas.length} 个区域` : '') }}</span>
          <span v-if="preview" class="type-mono">{{ preview.canvas.width }} × {{ preview.canvas.height }} px</span>
        </footer>
      </section>
    </main>
  </NConfigProvider>
</template>

<style lang="scss" src="./playground.scss"></style>
