<script setup lang="ts">
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {
  Check,
  ChevronRight,
  ClipboardCopy,
  Download,
  ExternalLink,
  File,
  Folder,
  FolderOpen,
  Import,
  Plus,
  RefreshCw,
  Save,
  Search,
  Trash2,
  Upload,
} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {examples} from '../../../packages/blueprint-builder/examples'
import type {Example} from '../../../packages/blueprint-builder/types'
import {changeMetadata, coverOf} from '../../../packages/blueprint-builder/cover'
import CoverSettings from './cover-settings.vue'
import CoverIcon from './cover-icon.vue'
import ItemIcon from './item-icon.vue'
import PanelFrame from './panel-frame.vue'

// =============== 工程、蓝图库和原生导入导出 ===============
// 说明：同时管理本机存档、桌面端盒子蓝图库双向读写与游戏蓝图编解码；切图前自动保护已修改工程。
const {ui, work, hud, file, command} = useBuilder()
const {
  list,
  code,
  codeScope,
  codeCount,
  origin,
  busy,
  status,
  boxAvailable,
  boxPage,
  boxLoading,
  boxError,
  boxSaving,
  boxLastSaved,
} = file
const {sync} = file
const {phase, path, caption, savedAt, hint, problem} = sync
const input = ref<HTMLInputElement>()
const text = ref('')
const remove = ref('')
const title = ref(work.value.name)
const description = ref(work.value.description)
const boxSearch = ref(file.boxQuery.value)
let boxSearchTimer = 0
const templates: {key: Example; icon: number; detail: string}[] = [
  {key: 'new', icon: 2401, detail: '从空白星球开始'},
  {key: 'line', icon: 1202, detail: '进出料、分拣器与产能'},
  {key: 'connect', icon: 2013, detail: '一格、两格、三格跨度'},
  {key: 'sorter', icon: 2317, detail: '选择出口、反向与产物过滤'},
  {key: 'ramp', icon: 2020, detail: '多层传送与分流端口'},
  {key: 'station', icon: 2104, detail: '仓容、供需与端口分配'},
  {key: 'polar', icon: 2205, detail: '极轴、回归线与经度接缝'},
]
const tabs = computed<Record<string, string>>(() => ({
  open: '新建与示例',
  cover: '蓝图设置',
  ...(boxAvailable.value ? {box: '盒子蓝图库'} : {}),
  local: ui.isolated ? '会话存档' : '本机存档',
  import: '导入蓝图',
  export: '导出游戏码',
}))
const boxFolders = computed(() => (boxPage.value?.items ?? []).filter((item) => item.type === 'folder'))
const boxBlueprints = computed(() => (boxPage.value?.items ?? []).filter((item) => item.type === 'blueprint'))
const boxSaveFolderLabel = computed(() => {
  const crumbs = boxPage.value?.breadcrumbs ?? []
  if (crumbs.length) return crumbs.map((c) => c.name).join(' / ')
  return file.boxParentId.value || origin.value?.parentId ? '当前蓝图目录' : '根目录'
})
// 封面页可独立缩排，嵌入窄栏时保留可读字号。其他标签仍按原有游戏窗口排布。
const compactCover = computed(() => ui.tabKey === 'cover' && ui.width * ui.scale < 645)
const changed = computed(() => title.value.trim() !== work.value.name || description.value !== work.value.description)
// 宿主可在输入过程中操作建筑或封面。只重置真正发生变化的字段，保留另一项尚未提交的文字。
watch([() => work.value, () => work.value.name], ([, nextName]) => {
  title.value = nextName
})
watch([() => work.value, () => work.value.description], ([, nextDesc]) => {
  description.value = nextDesc
})
watch(
  () => ui.tabKey,
  (key) => {
    if (key === 'box' && boxAvailable.value) {
      boxSearch.value = file.boxQuery.value
      void file.loadBoxLibrary(file.boxParentId.value, file.boxQuery.value)
    }
  },
  {immediate: true},
)
onBeforeUnmount(() => window.clearTimeout(boxSearchTimer))
function rename() {
  if (changed.value && title.value.trim())
    changeMetadata(work.value, {
      name: title.value.trim() === work.value.name ? undefined : title.value.trim(),
      description: description.value === work.value.description ? undefined : description.value,
    })
}
function load(event: Event) {
  const el = event.target as HTMLInputElement
  void file.importFile(el.files?.[0])
  el.value = ''
}
function saveVersion() {
  rename()
  void file.save()
}
function switchTab(id: string) {
  ui.tabKey = id
  remove.value = ''
}
function generate(selected = false) {
  rename()
  void file.generate(selected)
}
function selectSync() {
  rename()
  void sync.select()
}
function syncNow() {
  rename()
  void sync.now()
}
function saveFull() {
  rename()
  void file.exportAll()
}
function saveToBox() {
  rename()
  void file.saveToBoxLibrary(false)
}
function scheduleBoxSearch() {
  window.clearTimeout(boxSearchTimer)
  boxSearchTimer = window.setTimeout(() => {
    void file.loadBoxLibrary(file.boxParentId.value, boxSearch.value)
  }, 180)
}
function enterBoxFolder(parentId: string) {
  window.clearTimeout(boxSearchTimer)
  void file.loadBoxLibrary(parentId, boxSearch.value)
}
function inspect() {
  command('stats')
  ui.tab = 'audit'
}
</script>

<template>
  <!-- ~ 蓝图工程管理 -->
  <!-- * 说明：整合新建示例、桌面端盒子蓝图库、本机存档、导入与游戏码导出 -->
  <!-- * 交互：导入、另存、导出、存入盒子蓝图库与示例切换；删除本机存档需二次确认 -->
  <PanelFrame
    title="蓝图管理"
    :class="{'compact-cover': compactCover}"
    :width="compactCover ? Math.max(474, Math.floor((ui.width * ui.scale - 22) / 0.9)) : 714"
    :height="554"
    center
  >
    <div class="file-header">
      <button class="cover-open" title="蓝图设置" aria-label="编辑蓝图封面" @click="switchTab('cover')">
        <CoverIcon :cover="coverOf(work)" :size="51" />
      </button>
      <div>
        <input v-model="title" class="title" aria-label="蓝图名称" maxlength="100" @change="rename" />
        <div class="bp-caption">
          {{ work.nodes.size }} 个对象　{{ status || (ui.isolated ? '会话工程' : '本机工程')
          }}<span v-if="ui.isolated"> · 刷新后清空，请导出工程文件</span>
          <span v-if="origin" class="origin-tag">· 来自{{ origin.label }}</span>
        </div>
      </div>
      <button class="bp-button bp-right" :disabled="!title.trim() || busy" @click="saveVersion">
        <Save :size="15" />
        保存版本
      </button>
      <button class="bp-button" @click="file.download(true)">
        <Download :size="15" />
        工程文件
      </button>
    </div>
    <div class="bp-tabs">
      <button v-for="(name, id) in tabs" :key="id" :class="{on: ui.tabKey === id}" @click="switchTab(id)">
        {{ name }}
      </button>
    </div>
    <div v-if="ui.tabKey === 'open'">
      <div class="templates">
        <button v-for="t in templates" :key="t.key" :data-example="t.key" :disabled="busy" @click="file.create(t.key)">
          <ItemIcon :id="t.icon" :size="46" />
          <span>
            <b>{{ t.key === 'new' ? '新建空白工程' : examples[t.key] }}</b>
            <small>{{ t.detail }}</small>
          </span>
          <Plus v-if="t.key === 'new'" :size="16" />
          <FolderOpen v-else :size="16" />
        </button>
      </div>
      <div class="bp-line file-actions">
        <button v-if="boxAvailable" class="bp-button" @click="switchTab('box')">
          <FolderOpen :size="14" />
          从盒子蓝图库打开
        </button>
        <button class="bp-button" @click="ui.tabKey = 'import'">
          <Upload :size="14" />
          导入游戏码或旧工程
        </button>
        <button class="bp-button primary" @click="ui.tabKey = 'export'">
          <Download :size="14" />
          导出当前蓝图
        </button>
      </div>
      <p v-if="ui.isolated" class="bp-caption">
        切换前会为有改动的图纸保留会话版本。关闭或刷新页面前，请保存工程文件。
      </p>
      <p v-else class="bp-caption">
        切换前会为有改动的图纸保留本机版本。浏览器和桌面端各自存储，跨端迁移请使用工程文件。
      </p>
    </div>
    <!-- ~ 盒子蓝图库浏览器 -->
    <!-- * 说明：直连桌面端资源库的托管蓝图目录，支持目录导航、搜索并一键载入工厂蓝图 -->
    <!-- * 边界：戴森球球壳蓝图仅标注不可编辑，避免误载入破坏当前画布 -->
    <div v-else-if="ui.tabKey === 'cover'">
      <CoverSettings :compact="compactCover" />
      <div class="bp-title">
        蓝图说明 <small class="bp-right">{{ description.length }} / 1000</small>
      </div>
      <textarea
        v-model="description"
        class="description full"
        aria-label="蓝图说明"
        maxlength="1000"
        placeholder="填写蓝图用途、原料与放置条件"
        @change="rename"
      ></textarea>
      <p class="bp-caption">名称、说明与图标写入游戏蓝图。产能规划和显示设置随工程文件保存。</p>
    </div>
    <div v-else-if="ui.tabKey === 'box' && boxAvailable" class="box-library">
      <div class="bp-line box-toolbar">
        <div class="box-search">
          <Search :size="14" />
          <input
            v-model="boxSearch"
            aria-label="搜索盒子蓝图"
            placeholder="搜索盒子蓝图名称…"
            @input="scheduleBoxSearch"
            @keydown.enter="enterBoxFolder(file.boxParentId.value)"
          />
        </div>
        <button
          class="bp-button"
          :disabled="boxLoading"
          title="刷新盒子蓝图库"
          @click="file.loadBoxLibrary(file.boxParentId.value, boxSearch)"
        >
          <RefreshCw :size="14" />
          刷新
        </button>
        <button class="bp-button" title="在资源页管理蓝图目录与同步状态" @click="file.openBoxLibraryPage()">
          <ExternalLink :size="14" />
          资源页管理
        </button>
      </div>
      <nav class="box-breadcrumbs" aria-label="盒子蓝图目录">
        <button :class="{on: !boxPage?.breadcrumbs?.length}" @click="enterBoxFolder('')">蓝图根目录</button>
        <template v-for="crumb in boxPage?.breadcrumbs ?? []" :key="crumb.id">
          <ChevronRight :size="13" />
          <button :class="{on: crumb.id === boxPage?.parentId}" @click="enterBoxFolder(crumb.id)">
            {{ crumb.name }}
          </button>
        </template>
        <span v-if="boxPage" class="bp-right bp-caption">
          {{ boxPage.enabledBlueprints }} 启用 · 共 {{ boxPage.totalBlueprints }} 蓝图
        </span>
      </nav>
      <div v-if="boxLoading && !boxPage" class="empty">
        <p>正在读取盒子蓝图库…</p>
      </div>
      <div v-else-if="boxError" class="empty">
        <p class="bp-warn">{{ boxError }}</p>
        <button class="bp-button primary" @click="file.loadBoxLibrary(file.boxParentId.value, boxSearch)">重试</button>
      </div>
      <template v-else-if="boxFolders.length || boxBlueprints.length">
        <button
          v-for="folder in boxFolders"
          :key="folder.id"
          class="bp-line saved box-row box-folder"
          @click="enterBoxFolder(folder.id)"
        >
          <Folder :size="18" class="bp-warm" />
          <span>
            <b>{{ folder.name }}</b>
            <small>{{ folder.childCount }} 项</small>
          </span>
          <ChevronRight :size="15" class="bp-right bp-dim" />
        </button>
        <div v-for="item in boxBlueprints" :key="item.id" class="bp-line saved box-row">
          <File :size="18" :class="item.blueprintKind === 'sphere' ? 'bp-dim' : 'bp-cyan'" />
          <span>
            <b>
              {{ item.name }}
              <em v-if="item.state === 'enabled'" class="state-pill on">已启用</em>
              <em v-if="item.blueprintKind === 'sphere'" class="state-pill">球壳蓝图</em>
            </b>
            <small>{{ item.updatedAt || '本地托管蓝图' }}</small>
          </span>
          <button
            class="bp-button bp-right"
            :class="{primary: item.blueprintKind !== 'sphere'}"
            :disabled="busy || item.blueprintKind === 'sphere'"
            :title="
              item.blueprintKind === 'sphere' ? '戴森球球壳蓝图暂不支持在地面蓝图建造中打开' : '读取到当前画布编辑'
            "
            @click="file.openBoxBlueprint(item.id, {name: item.name, parentId: item.parentId, source: 'box-library'})"
          >
            {{ item.blueprintKind === 'sphere' ? '暂不支持' : '打开' }}
          </button>
        </div>
      </template>
      <div v-else class="empty">
        <FolderOpen :size="40" />
        <p>{{ boxSearch.trim() ? '没有匹配的盒子蓝图' : '当前蓝图目录为空' }}</p>
        <button class="bp-button" @click="file.openBoxLibraryPage()">前往资源页同步或导入</button>
      </div>
    </div>
    <div v-else-if="ui.tabKey === 'local'">
      <div v-for="row in list" :key="row.key" class="bp-line saved">
        <File :size="20" />
        <span>
          <b>{{ row.name }}{{ row.recovered ? ' · 多窗口恢复' : '' }}</b>
          <small>{{ new Date(row.updated).toLocaleString('zh-CN', {hour12: false}) }}　{{ row.count }} 个对象</small>
        </span>
        <button class="bp-button bp-right" @click="file.open(row.key)">
          {{ row.key === 'autosave' ? '恢复自动存档' : '打开' }}
        </button>
        <button
          v-if="row.key !== 'autosave'"
          class="bp-button"
          :class="{danger: remove === row.key}"
          @click="remove === row.key ? file.remove(row.key) : (remove = row.key)"
        >
          <Trash2 :size="14" />
          {{ remove === row.key ? '确认删除' : '删除' }}
        </button>
      </div>
      <div v-if="!list.length" class="empty">
        <FolderOpen :size="42" />
        <p>{{ ui.isolated ? '尚无会话存档' : '尚无本机存档' }}</p>
        <button class="bp-button primary" @click="command('save')">保存当前工程</button>
      </div>
    </div>
    <div v-else-if="ui.tabKey === 'import'">
      <input
        ref="input"
        type="file"
        hidden
        accept=".txt,.json,.gz,text/plain,application/json,application/gzip"
        @change="load"
      />
      <button class="drop-file" @click="input?.click()">
        <Import :size="22" />
        选择或拖入蓝图 .txt、工程 .json、.gz 或初版原型文件
      </button>
      <textarea
        v-model="text"
        class="code"
        aria-label="导入文本"
        placeholder="在此粘贴 BLUEPRINT:… 或工程 JSON"
        spellcheck="false"
      ></textarea>
      <div class="bp-line">
        <span class="bp-caption">游戏蓝图会匹配当前视角附近的兼容纬带。</span>
        <button class="bp-button bp-right primary" :disabled="busy || !text.trim()" @click="file.importText(text)">
          <Check :size="16" />
          校验并打开
        </button>
      </div>
    </div>
    <div v-else>
      <input
        v-model="description"
        class="description"
        aria-label="蓝图说明"
        maxlength="1000"
        placeholder="蓝图说明（可选）"
        @change="rename"
      />
      <!-- ~ 游戏文件同步 -->
      <!-- * 只绑定整图。选区手动下载、保存本机版本和桌面端入库都不修改绑定关系。 -->
      <div
        class="sync-line"
        :class="{warn: problem || phase === 'confirm', done: phase === 'saved'}"
        :data-sync-phase="phase"
      >
        <RefreshCw :size="17" />
        <div role="status" class="sync-info">
          <b>{{ sync.mode === 'download' ? '手动导出' : caption }}</b>
          <span v-if="savedAt"> · {{ savedAt }}</span>
          <small :title="problem || path || hint">{{ phase === 'confirm' ? path + ' · ' + hint : hint }}</small>
        </div>
        <template v-if="path">
          <button v-if="phase === 'confirm'" class="bp-button primary" :disabled="busy" @click="file.openSyncFile()">
            打开并同步
          </button>
          <button
            class="bp-button"
            :class="{danger: phase === 'confirm'}"
            :disabled="busy || phase === 'writing' || !work.nodes.size"
            @click="syncNow"
          >
            {{ phase === 'confirm' ? '覆盖并同步' : phase === 'error' ? '重试' : '立即同步' }}
          </button>
          <button class="bp-button" :disabled="busy" @click="sync.stop()">
            {{ phase === 'confirm' ? '取消' : '停止同步' }}
          </button>
        </template>
        <button
          v-else-if="sync.mode !== 'download'"
          class="bp-button"
          :disabled="busy || phase === 'choosing'"
          @click="selectSync"
        >
          <FolderOpen :size="14" />选择同步文件
        </button>
      </div>
      <div class="bp-line">
        <button class="bp-button primary" :disabled="busy || !work.nodes.size" @click="saveFull">
          <Download :size="14" />导出整图 .txt
        </button>
        <button class="bp-button" :disabled="busy || !work.nodes.size" @click="generate()">生成游戏码</button>
        <button
          class="bp-button"
          :disabled="busy || !hud.selected.size"
          title="自动带上底座上方的建筑和两端都被选中的分拣器"
          @click="generate(true)"
        >
          只导出选区（{{ hud.selected.size }}）
        </button>
        <button class="bp-button bp-right" @click="inspect">检查布局</button>
      </div>
      <textarea
        readonly
        class="code export-code"
        :value="code"
        aria-label="游戏蓝图码"
        spellcheck="false"
        placeholder="生成后可在此查看经原生编解码器严格回读的游戏蓝图字符串"
        @click="($event.target as HTMLTextAreaElement).select()"
      ></textarea>
      <div class="bp-line">
        <span class="bp-caption">
          {{
            code
              ? (codeScope === 'selection' ? '选区 ' : '整图 ') +
                codeCount +
                ' 个对象 · ' +
                code.length +
                ' 字符 · 已校验'
              : '尚未生成'
          }}
        </span>
        <button class="bp-button bp-right" :disabled="!code" @click="file.copyCode()">
          <ClipboardCopy :size="15" />
          复制游戏码
        </button>
        <button
          v-if="boxAvailable"
          class="bp-button"
          :disabled="busy || boxSaving || !work.nodes.size"
          :title="'严格校验并存入盒子蓝图库（' + boxSaveFolderLabel + '，同名覆盖），保存后可选择立即启用'"
          @click="saveToBox"
        >
          <Save :size="15" />
          {{ boxSaving ? '正在存入…' : code && codeScope === 'selection' ? '选区存入蓝图库' : '存入盒子蓝图库' }}
        </button>
        <button class="bp-button primary" :disabled="!code" @click="file.download(false)">
          <Download :size="15" />
          {{ codeScope === 'selection' ? '下载选区 .txt' : '下载 .txt' }}
        </button>
      </div>
      <div v-if="boxAvailable && boxLastSaved" class="bp-line saved-bar">
        <span class="bp-caption bp-cyan">已存入盒子蓝图库「{{ boxLastSaved.name }}」</span>
        <button class="bp-button bp-right" @click="file.openBoxLibraryPage()">前往资源页查看</button>
      </div>
      <div class="bp-caption">
        游戏码保存原生配方、物流站设置和连接。经纬度、目标产能、科技与显示偏好保留在工程文件中。落地还受游戏地形、资源和版本限制。
      </div>
    </div>
  </PanelFrame>
</template>

<style scoped lang="scss">
.file-header {
  display: flex;
  gap: 11px;
  align-items: center;
  padding: 6px 10px;
  background: linear-gradient(96deg, rgb(8 22 38 / 0.8), rgb(6 15 28 / 0.62));
  border: 1px solid rgb(116 202 238 / 0.22);
  border-left: 3px solid var(--bp-cyan);
  .title {
    font-size: 15px !important;
    font-weight: 600 !important;
    width: 286px;
  }
  .bp-caption {
    margin: 3px 0 0;
  }
}
.compact-cover {
  .file-header {
    display: grid;
    grid-template-columns: auto 1fr auto;
    gap: 5px 10px;
    > div {
      grid-area: 1/2/3/3;
      min-width: 0;
    }
    .cover-open {
      grid-row: 1/3;
    }
    .title {
      width: 100%;
    }
    .bp-button {
      margin: 0;
      justify-content: center;
    }
  }
  .bp-tabs button {
    padding: 6px;
  }
}
.cover-open {
  display: flex;
  &:hover {
    outline: 1px solid var(--bp-cyan);
  }
}
.description.full {
  height: 80px;
  resize: none;
}
.origin-tag {
  color: var(--bp-cyan);
  margin-left: 4px;
}
.templates {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 9px;
  margin-top: 14px;
  [data-example='new'] {
    grid-column: 1 / -1;
  }
  button {
    display: flex;
    gap: 14px;
    align-items: center;
    text-align: left;
    padding: 7px 16px 7px 12px;
    background:
      linear-gradient(rgb(112 204 242 / 0.05) 1px, transparent 1px) 0 0 / 16px 16px,
      linear-gradient(90deg, rgb(112 204 242 / 0.05) 1px, transparent 1px) 0 0 / 16px 16px,
      linear-gradient(125deg, rgb(20 52 78 / 0.78), rgb(9 24 42 / 0.88));
    border: 1px solid rgb(118 206 242 / 0.34);
    border-left: 3px solid rgb(104 218 252 / 0.65);
    min-height: 64px;
    clip-path: polygon(8px 0, 100% 0, 100% calc(100% - 8px), calc(100% - 8px) 100%, 0 100%, 0 8px);
    box-shadow: inset 0 1px 0 rgb(184 242 255 / 0.16);
    transition:
      background 0.14s,
      border-color 0.14s,
      box-shadow 0.14s;
  }
  button:hover {
    border-color: #96f2ff;
    background:
      linear-gradient(rgb(138 228 255 / 0.08) 1px, transparent 1px) 0 0 / 16px 16px,
      linear-gradient(90deg, rgb(138 228 255 / 0.08) 1px, transparent 1px) 0 0 / 16px 16px,
      linear-gradient(125deg, rgb(34 98 138 / 0.86), rgb(14 44 72 / 0.9));
    box-shadow: inset 0 0 16px rgb(86 220 255 / 0.24);
  }
  svg {
    color: #88cde6;
    margin-left: auto;
  }
}
.templates > button > span:not(.bp-item),
.saved > span:not(.bp-item) {
  display: grid;
  gap: 4px;
  min-width: 0;
  b {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    color: #eef9ff;
  }
  small {
    color: #a8c4d9;
    font-size: 11px;
  }
}
.file-actions {
  margin-top: 16px;
}
.saved {
  background: linear-gradient(96deg, rgb(10 28 46 / 0.84), rgb(7 19 34 / 0.76));
  border: 1px solid rgb(114 198 236 / 0.2);
  padding: 10px 12px;
  gap: 12px;
  border-left: 3px solid #5ee2ff;
}
.box-toolbar {
  margin-top: 0;
}
.box-search {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
  min-width: 180px;
  background: rgb(4 12 24 / 0.84);
  border: 1px solid rgb(104 166 204 / 0.44);
  padding: 0 8px;
  color: #8ebcd6;
  input {
    border: 0 !important;
    background: transparent !important;
    box-shadow: none !important;
    flex: 1;
    padding: 5px 0 !important;
  }
}
.box-breadcrumbs {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
  margin: 6px 0 8px;
  color: #8eb4cc;
  font-size: 12px;
  button {
    padding: 2px 6px;
    color: #aad7ee;
    &:hover,
    &.on {
      color: #ffffff;
      background: rgb(26 84 118 / 0.65);
    }
  }
}
.box-row {
  width: 100%;
  text-align: left;
  padding: 8px 11px;
  margin: 4px 0;
}
.box-folder {
  border-left-color: var(--bp-gold);
  &:hover {
    background: linear-gradient(96deg, rgb(22 58 88 / 0.88), rgb(12 34 56 / 0.8));
  }
}
.state-pill {
  font-style: normal;
  font-size: 10px;
  padding: 1px 6px;
  background: rgb(38 62 84 / 0.75);
  color: #bfd6e6;
  border: 1px solid rgb(124 176 208 / 0.36);
  &.on {
    background: rgb(18 104 118 / 0.78);
    color: #a6fbff;
    border-color: rgb(104 236 248 / 0.56);
  }
}
.saved-bar {
  background: rgb(12 46 68 / 0.68);
  border: 1px solid rgb(104 218 250 / 0.32);
  border-left: 3px solid #5ee6ff;
  padding: 5px 10px;
}
.drop-file,
.empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  width: 100%;
  height: 78px;
  color: #c8f1ff;
  background: rgb(22 64 96 / 0.28);
  border: 1px dashed rgb(124 214 252 / 0.56);
  margin: 12px 0;
  transition:
    background 0.14s,
    border-color 0.14s;
}
.drop-file:hover {
  background: rgb(32 94 134 / 0.42);
  border-color: #9af4ff;
}
.empty {
  height: 250px;
  flex-direction: column;
  gap: 6px;
}
.sync-line {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 8px;
  min-height: 54px;
  padding: 7px 12px;
  background: linear-gradient(94deg, rgb(16 73 99 / 0.62), rgb(9 29 49 / 0.64));
  border-left: 2px solid currentColor;
  color: var(--bp-cyan);
  &.warn {
    color: var(--bp-gold);
    small {
      color: #ffdfa7;
      white-space: normal;
      overflow-wrap: anywhere;
    }
  }
  &.done {
    color: #81edc0;
  }
  .sync-info {
    min-width: 0;
    flex: 1;
    font-size: 13px;
  }
  small {
    display: block;
    margin-top: 3px;
    font-size: 11.5px;
    line-height: 1.4;
    color: #bed6e4;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
}
.code,
.description {
  width: 100%;
}
.builder-viewport .code {
  height: 186px;
  &.export-code {
    height: 160px;
  }
  resize: none;
  line-height: 1.55;
  font: 12px var(--ds-font-mono);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  padding: 11px;
}
</style>
