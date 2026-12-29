<script setup lang="ts">
import {computed, provide, watch} from 'vue'
import {Check, CloudOff, FilePlus2, FolderOpen, Moon, Palette, Play, Save, SaveAll, ShieldAlert, Sun} from '@lucide/vue'
import {provideStudio} from './store'
import StudioCanvas from './StudioCanvas.vue'
import StudioInspector from './StudioInspector.vue'
import StudioShelf from './StudioShelf.vue'
import StudioBrowser from './StudioBrowser.vue'
import QuickShelf from './QuickShelf.vue'
import QuickInspector from './QuickInspector.vue'
import ThemePreview from '../components/theme/ThemePreview.vue'
import {sphereSnapshotKey} from '../services/theme/surface'
import {blankTheme, comparisonTheme} from '../services/theme/catalog'
import {normalizeHomeSphereConfig, DEFAULT_HOME_SPHERE_CONFIG} from '../composables/dysonSphere/useHomeSphereConfig'

// =============== 主工作台 ===============
// 说明：正式画布、预览与作品列表属于独立进程。启动和账号切换时先收起绘图区。
defineProps<{dark: boolean}>()
const emit = defineEmits<{theme: []; initialTheme: [dark: boolean]}>()
const {model, session, controls, quick} = provideStudio()
const sphere = computed(() => {
  try { return normalizeHomeSphereConfig(JSON.parse(session.library?.sphereParams || '{}')) }
  catch { return DEFAULT_HOME_SPHERE_CONFIG }
})
provide(sphereSnapshotKey, () => sphere.value)
// 只取首次启动时的日夜设置。重新打开作品、联网核验不能覆盖用户正在试看的外观。
watch(() => session.authorized, ok => { if (ok) emit('initialTheme', session.library?.appTheme === 'dark') })
const starts = [
  {key: 'box', label: '从盒子原版开始'}, {key: 'empty', label: '从空白画布开始'}, {key: 'atlas', label: '双图鉴示例'},
]
function newWork(key: string) {
  void session.newWork(key === 'empty' ? blankTheme() : key === 'atlas' ? comparisonTheme() : undefined)
}
</script>
<template>
  <!-- ~ 权益门禁先于作品列表与图层 -->
  <div v-if="!session.authorized" class="studio-window studio-guard">
    <ShieldAlert v-if="!session.loading" :size="36" :stroke-width="1.3" />
    <n-spin v-else size="medium" />
    <h2>{{ session.loading ? '正在核验设计器权益' : '暂时无法进入设计器' }}</h2>
    <p>{{ session.notice }}</p>
    <div v-if="!session.loading" class="studio-row">
      <button class="studio-btn line" @click="session.quit()">关闭</button>
      <button class="studio-btn primary" @click="session.start">重新核验</button>
    </div>
  </div>
  <div v-else class="studio-window studio-shell">
    <header class="studio-heading" :inert="session.loading || session.saving || session.preview">
      <div class="wordmark"><Palette :size="22" :stroke-width="1.65" />主题设计器</div>
      <div class="mode-choice" role="group" aria-label="编辑模式">
        <button :aria-pressed="quick.simple" @click="quick.changeMode(true)">简易调整</button>
        <button :aria-pressed="!quick.simple" title="逐个修改控件、图层和布局" @click="quick.changeMode(false)">进阶编辑</button>
      </div>
      <span class="studio-sep" />
      <input class="work-name" v-model="model.doc.name" aria-label="主题名称" maxlength="60" placeholder="未命名主题" />
      <div class="state-note studio-muted" :title="session.titleProblem || session.issue || session.status">
        <CloudOff v-if="!session.online" :size="14" />
        <Check v-else-if="!session.issue && !session.titleProblem" :size="14" />{{ session.status }}
      </div>
      <span class="studio-grow" />
      <button class="studio-ico" :aria-label="dark ? '切到日间预览' : '切到夜间预览'" :title="dark ? '日间外观' : '夜间外观'" @click="emit('theme')">
        <component :is="dark ? Sun : Moon" :size="16" />
      </button>
      <span class="studio-sep" />
      <n-dropdown trigger="click" :options="starts" @select="newWork">
        <button class="studio-btn" :disabled="session.saving" title="新建作品，当前编辑将暂存"><FilePlus2 :size="16" />新建</button>
      </n-dropdown>
      <button class="studio-btn" :disabled="session.saving" @click="session.browse"><FolderOpen :size="16" />打开</button>
      <span class="studio-sep" />
      <button class="studio-btn line" @click="session.showPreview()"><Play :size="15" />预览</button>
      <button class="studio-ico" :title="session.titleProblem || '另存为新作品 (Ctrl + Shift + S)'" aria-label="另存为新作品" :disabled="session.saving || !!session.titleProblem"
        @click="session.save(true)"><SaveAll :size="16" /></button>
      <button class="studio-btn primary" :disabled="session.saving || !!session.titleProblem" :title="session.titleProblem || '保存到我的主题 (Ctrl + S)'" @click="session.save()">
        <Save :size="15" />{{ session.saving ? '保存中' : '保存' }}
      </button>
    </header>
    <div v-if="session.titleProblem && !session.preview" class="studio-row studio-notice title-warning" role="alert">
      {{ session.titleProblem }}，补回后才能保存。<span class="studio-grow" />
      <button class="studio-btn primary" :disabled="session.saving" @click="model.repairTitle">补回入口</button>
    </div>
    <div v-else-if="session.notice || session.issue" class="studio-row studio-notice" role="status">
      {{ session.issue || session.notice }}<span class="studio-grow" />
      <button v-if="!session.online" class="studio-btn line" @click="session.start">重新核验</button>
    </div>
    <div v-show="!session.preview" class="panels" :class="{simple:quick.simple}" :inert="!controls.canEdit">
      <QuickShelf v-if="quick.simple" />
      <StudioShelf v-else />
      <StudioCanvas />
      <QuickInspector v-if="quick.simple" />
      <StudioInspector v-else />
    </div>
    <StudioBrowser />
    <div v-if="session.preview" class="studio-preview">
      <ThemePreview :theme="model.doc" :version="session.library?.appVersion" :initial="model.current" :visit="session.visit" :media="{session: session.session}" @back="session.preview = false">
        <button class="studio-btn line" @click="session.preview = false">返回设计</button>
      </ThemePreview>
    </div>
  </div>
</template>
<style scoped lang="scss">
.studio-guard, .studio-shell { height: 100vh; display: flex; flex-direction: column; overflow: hidden; }
.studio-guard { align-items: center; justify-content: center; gap: 16px; h2 { font-size: 18px; font-weight: 600; } }
.studio-shell { --left-size: clamp(216px, 19vw, 294px); --right-size: clamp(260px, 21vw, 315px); }
.mode-choice {
  display: flex; align-items: center; gap: 3px; border-radius: 5px; background: var(--ds-bg-app); padding: 3px;
  button { border-radius: 3px; padding: 5px 12px; font-size: 12px; cursor: pointer; color: var(--ds-text-secondary); white-space: nowrap; }
  button:hover { color: var(--ds-text-primary); }
  [aria-pressed=true] { color: var(--ds-brand); background: var(--studio-side); font-weight: 600; box-shadow: 0 1px 3px #0001; }
}
.simple { --left-size: clamp(204px, 16.6vw, 270px); --right-size: clamp(262px, 21vw, 334px); }
.studio-heading {
  display: flex; height: 55px; flex: none; align-items: center; gap: 7px; padding: 0 16px 0 18px;
  border-bottom: 1px solid var(--studio-rule); background: var(--studio-side);
  .wordmark { display: flex; gap: 10px; align-items: center; font-size: 15px; font-weight: 650; margin-right: 7px; }
  .wordmark svg { color: var(--ds-brand); }
  .work-name {
    font-size: 14px; font-weight: 500; width: clamp(102px, 16vw, 300px); background: none; padding: 5px 8px;
    outline: none; border-radius: 3px; cursor: text; color: var(--ds-text-primary); text-overflow: ellipsis;
    &:hover, &:focus { background: var(--ds-hover-bg); } &:focus { box-shadow: inset 0 0 0 1px var(--studio-rule); }
  }
  .state-note { display: flex; align-items: center; gap: 5px; }
  .studio-btn { min-height: 30px; }
  .studio-btn.primary { padding-inline: 16px; }
}
.studio-notice { padding: 7px 20px; color: var(--ds-text-secondary); font-size: 12px; border-bottom: 1px solid var(--studio-rule); }
.title-warning { background: color-mix(in srgb, #e69d22 14%, var(--studio-side)); color: var(--ds-text-primary); font-size: 13px; }
.panels { display: grid; grid-template-columns: var(--left-size) minmax(0, 1fr) var(--right-size); flex: 1; min-height: 0; }
.studio-preview { position: absolute; inset: 0; z-index: 50; background: var(--studio-side); }
@media (max-width:1180px) {
  .studio-heading { padding-inline: 12px; gap: 5px;
    .work-name { width: 14vw; } .wordmark { font-size: 14px; gap: 6px; margin-right: 2px; }
    .studio-btn { padding-inline: 7px; } .studio-sep { margin-inline: 3px; }
    .mode-choice button { padding-inline: 8px; }
  }
}
</style>
