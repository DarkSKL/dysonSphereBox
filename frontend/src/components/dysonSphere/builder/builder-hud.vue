<script setup lang="ts">
import {displayOptions} from '../../../packages/blueprint-builder/display'
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {
  BatteryCharging,
  Camera,
  ChartNoAxesCombined,
  Crosshair,
  Expand,
  FolderOpen,
  Grid2x2,
  Play,
  Pause,
  Sparkles,
  MessageSquareWarning,
  Tags,
  Hammer,
  HelpCircle,
  Minimize2,
  Moon,
  Mouse,
  MousePointer2,
  Sun,
  Redo2,
  Save,
  Search,
  Settings,
  Trash2,
  Undo2,
  X,
} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {stockLeft} from '../../../packages/blueprint-builder/inventory'
import {clamp} from '../../../packages/blueprint-builder/planet'
import {slotFace, slotPad} from '../../../packages/blueprint-builder/connections'
import {beltPorts} from '../../../packages/blueprint-builder/logistics'
import {contactLayout, sorterStage} from '../../../packages/blueprint-builder/sorter-hud'
import {attachedSorters} from '../../../packages/blueprint-builder/sorter-pattern'
import {manufacturing, recipeOf, productionSetting} from '../../../packages/blueprint-builder/production'
import {info, byMachine, isArm} from '../../../packages/blueprint-builder/catalog'
import BuilderGuide from './builder-guide.vue'
import HoverCard from './hover-card.vue'
import DisplayMenu from './display-menu.vue'
import ToolDock from './tool-dock.vue'
import PlanetDial from './planet-dial.vue'
import ItemIcon from './item-icon.vue'

// =============== 建造视图提示 ===============
const {ui, hud, options, work, tool, edit, command, chosen, recent, file} = useBuilder()
const {path: syncPath, phase: syncPhase, caption: syncCaption, hint: syncHint, savedAt: syncTime} = file.sync
const changes = computed(() =>
  options.stock
    ? recent.value
        .filter((o) => o.amount < 0)
        .map((o) => ({...o, amount: -o.amount, count: stockLeft(o.item, o.count)}))
    : recent.value,
)
const now = ref(new Date())
const started = now.value.getTime()
const elapsed = computed(() => {
  const n = Math.max(0, Math.floor((now.value.getTime() - started) / 1000))
  return [Math.floor(n / 3600), Math.floor(n / 60) % 60, n % 60].map((t) => String(t).padStart(2, '0')).join(':')
})
const topTip = ref('')
const sandbox = ref(false)
function closeTools(e: Event) {
  if (e.target instanceof Element && e.target.closest('.bp-dock .tag,.top-right')) return
  sandbox.value = false
}
function escapeTools(e: KeyboardEvent) {
  if (e.code !== 'Escape') return
  e.stopPropagation()
  sandbox.value = false
}
// 关闭界面动画时没有 animationend 事件，升级提示仍应自动收起。
watch(
  () => hud.gradeNotice?.key,
  (key, _, cleanup) => {
    if (key == null) return
    const timer = window.setTimeout(() => {
      hud.gradeNotice = undefined
    }, 1100)
    cleanup(() => window.clearTimeout(timer))
  },
)
watch(sandbox, (active, _, cleanup) => {
  topTip.value = ''
  if (!active) return
  window.addEventListener('pointerdown', closeTools, true)
  window.addEventListener('keydown', escapeTools, true)
  cleanup(() => {
    window.removeEventListener('pointerdown', closeTools, true)
    window.removeEventListener('keydown', escapeTools, true)
  })
})
watch(
  () => [ui.panel, ui.active],
  () => (sandbox.value = false),
)
const clock = window.setInterval(() => {
  now.value = new Date()
}, 1000)
onBeforeUnmount(() => window.clearInterval(clock))
const shortcuts = computed(() => {
  const close = [['RMB', '退出建造模式']]
  const settings = [
    ['<', '复制建筑设置'],
    ['>', '粘贴建筑设置'],
  ]
  if (ui.panel === 'entity') {
    const node = chosen.value
    if (!node || !byMachine.has(node.item)) return close
    if (manufacturing(node.item) && recipeOf(node)?.inputs.length)
      return [...close, ['Tab', '放入原料'], ['~', '取走产物'], ...settings]
    return [...close, ['Tab', '选择' + productionSetting(node.item)], ...settings]
  }
  if (ui.panel !== 'none') return []
  if (hud.camera.distance > 300 && tool.mode === 'select')
    return [
      ['LMB', hud.hover ? '聚焦建筑' : '进入当地施工'],
      ['RMB', '拖动旋转星球'],
      ['G', '开关经纬网'],
      ['M', '返回近景'],
    ]
  switch (tool.mode) {
    case 'place':
      return [
        ['LMB', '确定建造'],
        ...([2020, 2030, 2107, 2313].includes(tool.item) ? [] : [['LMB', '按住拖动 批量建造']]),
        ['R', '旋转建筑'],
        ...(tool.item === 2020
          ? [['Tab', '切换样式']]
          : tool.source && attachedSorters(work.value, tool.source).length
            ? [['Tab', tool.include.arm ? '仅复制建筑' : '携带分拣器']]
            : [2201, 2202, 2212, 2301, 2316].includes(tool.item)
              ? [['SHIFT', '按住切换吸附模式']]
              : []),
        ['RMB', '放回物品'],
      ]
    case 'belt':
      return [
        ['LMB', hud.anchor ? '确定线路' : '确定起点'],
        ['RMB', hud.anchor ? '重新绘制' : '放回物品'],
        ...(hud.anchor ? [['R', '变换路径']] : []),
        ['SHIFT', '不会吸附到建筑'],
        ...(tool.level || hud.anchor?.h
          ? [
              ['CTRL', '按住让基座吸附鼠标指针'],
              ['Tab', '变换升降路径'],
            ]
          : []),
        ['↑↓', '升高/下降一级'],
        ['←→', '向左/右倾斜'],
        ['Num 0', '重置至地面'],
      ]
    case 'arm': {
      const locked = hud.contact?.first
      const pickup = locked ? hud.contact?.reversed : !hud.contact?.reversed
      const next = hud.bad
        ? '重新选择落点'
        : hud.sorter
          ? '确定建造'
          : locked && sorterStage(hud) === 'aim'
            ? '改用此端口'
            : pickup
              ? '选择取货点'
              : '选择卸货点'
      return [
        ['LMB', next],
        ['R', '反转分拣方向'],
        ['Tab', hud.sorter?.options.length ? '切换过滤物品' : '设置过滤器'],
        ['RMB', locked ? '取消已选端点' : '放回物品'],
      ]
    }
    case 'remove':
    case 'upgrade': {
      const mode = tool.mode === 'remove' ? '拆除' : tool.grade === 1 ? '升级' : '降级'
      return [
        ['LMB', '点击建筑确认' + mode],
        ['SHIFT+LMB', '连锁' + mode],
        ['RMB', '退出' + (tool.mode === 'remove' ? '拆除' : '升级') + '模式'],
        ...(tool.scope === 'area'
          ? [
              ['+', '扩大光标'],
              ['−', '缩小光标'],
            ]
          : []),
        ...(tool.mode === 'upgrade' ? [['↑↓', '升级/降级设施']] : []),
      ]
    }
    case 'paste':
    case 'move':
      return [
        ['LMB', '确认落点'],
        ['R', '旋转布局'],
        ['Shift', '保持间距和朝向'],
        ['J', '输入经纬度放置'],
        ['RMB', '取消操作'],
      ]
    case 'box':
      return [
        ['拖动', '框选区域'],
        ['Shift', '追加选区'],
        ['RMB', '退出框选'],
      ]
    default:
      return hud.hover && !isArm(hud.hover) ? [...close, ...settings] : hud.group >= 0 ? close : []
  }
})
// =============== 实际端口定位 ===============
// 只跟踪窗口当前指向的一处接线。坐标来自三维端口，小地图转向或改变镜头后仍贴着同一个端口。
const portLabel = computed(() => {
  const focus = hud.portFocus
  const rig = edit.value?.rig
  if (
    !focus ||
    !rig ||
    ui.panel !== 'entity' ||
    !chosen.value ||
    chosen.value.id !== focus.id ||
    tool.mode !== 'select'
  )
    return
  void hud.camera
  const port = beltPorts(work.value, chosen.value)[focus.slot]
  if (!port || rig.globe) return
  const pt = rig.screen(slotPad(port.pin, slotFace.lift))
  if (!pt.visible) return
  const scale = Math.max(1, 0.93 / ui.scale)
  const x = pt.x / ui.scale,
    y = pt.y / ui.scale
  const gap = clamp(0.68 / rig.pixel / ui.scale, 14 * scale, 72 * scale)
  const top = y < gap + 30 * scale ? y + gap : y - gap - 24 * scale
  return {
    text: '#' + (focus.slot + 1) + '　' + port.dir,
    style: {
      left: clamp(x - 36 * scale, 4, ui.width - 76 * scale) + 'px',
      top: clamp(top, 4, ui.height - 26 * scale) + 'px',
      transform: 'scale(' + scale + ')',
      color: port.dir === '输入' ? '#87efff' : port.dir === '输出' ? '#ffe09a' : '#f3f7fb',
    },
  }
})
// 鼠标保持在真实落点，方向窗和操作文字在槽位之外排布。
const hintZoom = computed(() => (tool.mode === 'arm' ? Math.max(1, Math.min(0.85 / ui.scale, ui.width / 785)) : 1))
const contactStage = computed(() => {
  if (tool.mode === 'arm') return sorterStage(hud)
  const pin = hud.contact?.target
  if (tool.mode !== 'belt' || !pin?.port) return
  if (hud.bad) return 'blocked'
  if (hud.anchor?.port === pin.id && hud.anchor.slot === pin.slot) return 'locked'
  return hud.anchor || hud.contact?.first ? 'ready' : 'aim'
})
const connectionLayout = computed(() => {
  if (!contactStage.value || !edit.value || !hud.pointer || !hud.hint) return
  return contactLayout(hud, edit.value.rig, ui, options.tips ? shortcuts.value.length : 0, hintZoom.value)
})
const atFirst = computed(() => {
  const c = hud.contact
  return !!c?.first && c.target?.id === c.first.id
})
const holding = computed(() => !!hud.contact?.first && !atFirst.value)
const cursorLines = computed(() => {
  const lines = hud.detail.split('　')
  if (!options.stock) {
    if (tool.mode === 'belt') return [lines[0]]
    if (hud.sorter && lines[1]) lines[1] = '(' + lines[1] + ')'
    return lines
  }
  const amount = stockLeft(tool.item, work.value.counts.get(tool.item) ?? 0)
  // 实录中这里一直显示确认本次放置前的余量。建造数量、坡度和往返速度各有专门的提示。
  const name = [lines[0], '(' + amount + ')']
  if (tool.mode === 'belt' || tool.mode === 'arm') return name
  return name.concat(lines.slice(1).filter((s) => s !== '可接电网'))
})
const heightText = computed(() => {
  const value = hud.beltHeight
  if (!value) return ''
  const from = +value.from.toFixed(2),
    to = +value.to.toFixed(2)
  return '建造高度：' + (from === to ? to : from + ' ~ ' + to) + ' 层'
})
const cursorStyle = computed(() => {
  const p = hud.pointer,
    u = ui.scale
  if (!p) return
  const x = p.x / u,
    y = p.y / u
  if (connectionLayout.value) return connectionLayout.value.cursor
  if (building.value)
    return {
      left: clamp(x - 54, 8, ui.width - 123) + 'px',
      top:
        clamp(
          y + 24,
          hud.beltHeight?.slope ? 97 : hud.beltHeight ? 78 : 57,
          ui.height - Math.max(51, 15 * cursorLines.value.length + 5),
        ) + 'px',
    }
  if (editing.value)
    return {
      left: clamp(x + 143 > ui.width ? x - 155 : x + 15, 6, ui.width - 148) + 'px',
      top: clamp(y - 52, 6, ui.height - 60) + 'px',
    }
  const nearKeys = options.tips && y > ui.height * 0.28 - 50 && y < ui.height * 0.29 + shortcuts.value.length * 28 + 20
  return {
    left: clamp(x > ui.width - (nearKeys ? 411 : 280) ? x - 251 : x + 25, 8, ui.width - 260) + 'px',
    top: clamp(y - 10, 16, ui.height - 78) + 'px',
  }
})
const rectStyle = computed(() => {
  const a = hud.rect!
  return {
    left: a.x / ui.scale + 'px',
    top: a.y / ui.scale + 'px',
    width: a.w / ui.scale + 'px',
    height: a.h / ui.scale + 'px',
  }
})
const mode = computed(() => (tool.mode === 'remove' ? 'red' : tool.mode === 'upgrade' ? 'green' : ''))
const building = computed(() => ['arm', 'belt', 'place'].includes(tool.mode))
const editing = computed(() => tool.mode === 'remove' || tool.mode === 'upgrade')
const moving = computed(() => tool.mode === 'move' || tool.mode === 'paste')
</script>

<template>
  <!-- ~ 工作区与快速操作 -->
  <!-- * 说明：操作入口位于四角，中央区域留给球面交互和原位提示 -->
  <div class="bp-hud" :class="mode">
    <div class="project-strip">
      <button class="name" title="打开蓝图工程" @click="command('open')">
        <FolderOpen :size="16" />
        {{ work.name }}
      </button>
      <div class="meta">
        <button
          aria-label="保存工程"
          :title="ui.isolated ? '会话暂存，刷新后清空　Ctrl / ⌘ + S' : '保存本机工程　Ctrl / ⌘ + S'"
          @click="command('save')"
        >
          <Save :size="14" />
        </button>
        <button title="物品清单" @click="command('inventory')">{{ work.nodes.size }}　个对象</button>
        <button title="查找建筑" aria-label="查找建筑" @click="command('find')"><Search :size="13" /></button>
        <button :disabled="!work.canUndo" title="撤销" aria-label="撤销" @click="command('undo')">
          <Undo2 :size="14" />
        </button>
        <button :disabled="!work.canRedo" title="重做" aria-label="重做" @click="command('redo')">
          <Redo2 :size="14" />
        </button>
      </div>
      <button
        v-if="syncPath"
        class="file-sync"
        :class="syncPhase"
        :title="syncHint"
        aria-label="查看游戏蓝图同步状态"
        @click="command('export')"
      >
        <i></i>
        整图{{ syncCaption }}
        <span v-if="syncPhase === 'saved'">{{ syncTime }}</span>
      </button>
      <div v-if="options.stats" class="bp-perf">
        可见 {{ ui.fps.visible }}　绘制 {{ ui.fps.calls }}　{{ Math.round(ui.fps.triangles / 100) / 10 }} k△
        <br />
        移动 {{ ui.fps.frameMs.toFixed(1) }} ms　像素比 {{ ui.fps.ratio.toFixed(2) }}
      </div>
    </div>
    <!-- ~ 建造反馈与操作提示 -->
    <!-- * 说明：备料试算时只展示回收，放置直接更新工具栏与光标数字。图纸计数模式显示每次事务的净增减 -->
    <BuilderGuide :hidden="sandbox" />
    <TransitionGroup name="bp-arrival" tag="div" class="bp-changes">
      <div v-for="o in changes" :key="o.item">
        <ItemIcon :id="o.item" :size="33" />
        <span>
          {{ info(o.item).name }}
          <small :class="{out: o.amount < 0}">{{ o.amount > 0 ? '+' : '' }}{{ o.amount }}</small>
        </span>
        <b>{{ o.count }}</b>
      </div>
    </TransitionGroup>

    <!-- ~ 准星、框选和快捷键提示 -->
    <!-- * 边界：本层不接收指针事件；工具交互仍由下方画布捕获 -->
    <div v-if="hud.rect" class="selection-box" :style="rectStyle"></div>
    <div v-if="portLabel" class="port-label" :style="portLabel.style">{{ portLabel.text }}</div>
    <!-- ~ 升降级反馈 -->
    <!-- * 说明：提示留在点击处，鼠标移到下一处时仍能看见上一笔结果 -->
    <div
      v-if="hud.gradeNotice"
      :key="hud.gradeNotice.key"
      class="grade-notice"
      :style="{
        left: clamp(hud.gradeNotice.x / ui.scale, 6, ui.width - 72) + 'px',
        top: clamp(hud.gradeNotice.y / ui.scale - 8, 45, ui.height - 20) + 'px',
      }"
      @animationend="hud.gradeNotice = undefined"
    >
      {{ hud.gradeNotice.delta > 0 ? '已升级！' : '已降级！' }}
    </div>
    <template v-if="hud.pointer && !hud.rect && (hud.hint || editing)">
      <div
        v-if="moving || editing || (hud.bad && building)"
        class="aim"
        :class="{failed: hud.bad}"
        :style="{left: hud.pointer.x / ui.scale + 'px', top: hud.pointer.y / ui.scale + 'px'}"
      >
        <Crosshair v-if="moving" :size="45" :stroke-width="2.4" />
        <X v-if="tool.mode === 'remove'" class="erase" :size="23" :stroke-width="4.5" />
        <svg
          v-else-if="tool.mode === 'upgrade'"
          class="grade-marker"
          :style="{rotate: tool.grade < 0 ? '180deg' : '0deg'}"
          width="21"
          height="21"
          viewBox="0 0 24 24"
          fill="currentColor"
        >
          <path d="M12 1 23 12h-7v11H8V12H1z" stroke="#082" />
          <path d="M3 11 12 2l9 9-9-6z" fill="white" opacity=".55" />
        </svg>
        <span v-if="hud.bad" :class="{ban: building}">⊘</span>
      </div>
      <!-- ~ 建造指针 -->
      <!-- * 说明：以画布实际命中坐标为锚点。准星与 A/B 不随文字在屏幕边缘的避让而偏移 -->
      <div
        v-if="building"
        class="build-pointer"
        aria-hidden="true"
        :style="{
          left: hud.pointer.x / ui.scale + 'px',
          top: hud.pointer.y / ui.scale + 'px',
          scale: connectionLayout?.zoom,
        }"
      >
        <template v-if="tool.mode === 'arm'">
          <svg
            v-if="!hud.bad"
            class="ring"
            width="19"
            height="19"
            viewBox="0 0 20 20"
            fill="none"
            stroke-linecap="round"
          >
            <circle cx="10" cy="10" r="4.7" stroke="#593512" stroke-width="3.4" />
            <circle cx="10" cy="10" r="4.7" stroke="#f2ba45" stroke-width="1.7" />
            <path d="M6 8Q9 4 13 7" stroke="#fff3a0" />
            <path d="M10 10l6 6" stroke="#6d3d0a" stroke-width="3.1" />
            <path d="M10 10l6 6" stroke="#ffda63" stroke-width="1.6" />
          </svg>
          <b :class="{end: holding, failed: hud.bad}">{{ holding ? 'B' : 'A' }}</b>
        </template>
        <svg v-else-if="!hud.bad" width="18" height="20" viewBox="0 0 18 20">
          <path d="M1 1 16 12 10 13 6 18Z" fill="#f8c244" stroke="#673c0c" stroke-width="1.4" stroke-linejoin="round" />
          <path d="M1 1 16 12 8 10Z" fill="#ffed9d" />
          <path d="M4.3 6 10.9 11.6 7.1 11.2 6 14Z" fill="#a96812" />
          <path d="M1 1 6 18 5.6 11Z" fill="#ffe26c" />
        </svg>
      </div>
      <!-- ~ 分拣方向、速度与多产物快捷过滤 -->
      <!-- * 交互：按 Tab 或左右键轮换，R 反向。浮层不阻挡画布的第二次点击 -->
      <div v-if="hud.sorter && !hud.bad" class="sorter-guide" :style="connectionLayout?.panel">
        <div
          class="sorter-direction"
          :class="{
            receiving: hud.sorter.direction === '输入',
            unlinked: hud.sorter.direction === '无连接' || hud.sorter.direction === '桥接',
          }"
        >
          <strong>{{ hud.sorter.direction }}</strong>
          <i v-if="hud.sorter.direction !== '无连接'" :style="{transform: 'rotate(' + hud.sorter.angle + 'deg)'}"></i>
          <span>{{ hud.sorter.speed.toFixed(2) }} 往返/秒</span>
        </div>
        <div v-if="hud.sorter.options.length" class="quick-filter">
          <strong>过滤器</strong>
          <div class="choices">
            <span
              v-for="id in hud.sorter.options"
              :key="id"
              :class="{chosen: hud.sorter.filter === id, blank: !id}"
              :data-filter="id"
              :aria-selected="hud.sorter.filter === id"
            >
              <ItemIcon v-if="id" :id="id" :size="28" />
              <template v-else>无</template>
            </span>
          </div>
          <span>
            按
            <b>Tab / ← →</b>
            快速设置
          </span>
        </div>
      </div>
      <HoverCard v-if="tool.mode === 'select' && hud.hover && !edit?.rig.globe" :key="hud.hover.id" :node="hud.hover" />
      <div
        v-else-if="hud.hint"
        class="cursor"
        :aria-description="hud.detail"
        :data-contact="contactStage"
        :data-first-slot="hud.contact?.first?.slot"
        :data-reversed="hud.contact?.reversed"
        :data-target-slot="hud.contact?.target?.slot"
        :class="{
          failed: hud.bad,
          plain: tool.mode === 'select',
          connecting: building && !contactStage,
          editing,
          leftward: hud.pointer.x / ui.scale > ui.width - (options.tips && tool.mode === 'belt' ? 301 : 164),
        }"
        :style="cursorStyle"
      >
        <template v-if="building">
          <strong>
            {{ hud.hint }}
            <template v-if="hud.beltHeight">
              <small>{{ heightText }}</small>
              <small v-if="hud.beltHeight.slope">
                最大坡度：{{ Number.isFinite(hud.beltHeight.slope) ? hud.beltHeight.slope : '垂直' }}
              </small>
            </template>
          </strong>
          <span v-if="contactStage">{{ cursorLines.join(' ') }}</span>
          <template v-else
            ><span v-for="(line, i) in cursorLines" :key="i">{{ line }}</span></template
          >
        </template>
        <template v-else>
          <strong>{{ hud.hint }}</strong>
          <span>{{ hud.detail }}</span>
        </template>
      </div>
    </template>
    <div v-if="options.tips && ui.width > 1080 && ui.panel === 'none'" class="hints" :style="{scale: hintZoom}">
      <div v-for="([key, text], i) in shortcuts" :key="i">
        <template v-if="key === 'SHIFT+LMB'">
          <kbd :class="{held: hud.pointer?.shift}">SHIFT</kbd>
          +
        </template>
        <kbd
          :class="{
            held: (key === 'SHIFT' && hud.pointer?.shift) || (key === 'CTRL' && hud.pointer?.ctrl),
            mouse: key.endsWith('MB'),
          }"
        >
          <Mouse v-if="key.endsWith('MB')" :size="20" />
          <span>{{ key.endsWith('MB') ? key.at(-3) : key }}</span>
        </kbd>
        {{ text }}
      </div>
    </div>
    <div v-if="hud.selected.size && !chosen && ui.panel === 'none'" class="selection-controls">
      <span>已选 {{ hud.selected.size }}</span>
      <button @click="edit?.copy()">复制</button>
      <button @click="edit?.paste()">粘贴</button>
      <button @click="edit?.copy(true)">移动</button>
      <button @click="edit?.rotate()">旋转</button>
      <DisplayMenu />
      <button @click="command('export')">导出选区</button>
      <button title="拆除选区" @click="command('delete')"><Trash2 :size="15" /></button>
      <button title="清除选区" @click="edit?.select([])"><X :size="15" /></button>
    </div>

    <!-- ~ 四角仪表 -->
    <!-- * 交互：右侧按钮分别打开图纸、清单、统计、搜索与偏好；中心按钮提供直接导出 -->
    <PlanetDial />
    <ToolDock v-model:sandbox="sandbox">
      <template #sandbox>
        <div v-show="sandbox" class="top-right" role="toolbar" aria-label="沙盒工具" @mouseleave="topTip = ''">
          <button
            v-for="{key, label, text} in displayOptions"
            :key="key"
            :title="(options[key] ? '关闭' : '开启') + label + '　' + text"
            :aria-label="label"
            :aria-pressed="options[key]"
            :class="{on: options[key]}"
            @mouseenter="topTip = label + (options[key] ? ' · 已开启' : ' · 已关闭')"
            @click="options[key] = !options[key]"
          >
            <component
              :is="
                key === 'animations'
                  ? options[key]
                    ? Pause
                    : Play
                  : key === 'labels'
                    ? MessageSquareWarning
                    : Sparkles
              "
              :size="15"
            />
          </button>
          <i aria-hidden="true"></i>
          <button
            :title="options.night ? '切换日间照明' : '切换夜间施工照明'"
            aria-label="切换施工照明"
            @mouseenter="topTip = options.night ? '切换日间照明' : '切换夜间照明'"
            @click="options.night = !options.night"
          >
            <component :is="options.night ? Sun : Moon" :size="16" />
          </button>
          <button
            title="网格　G"
            aria-label="网格"
            :class="{on: options.grid}"
            @mouseenter="topTip = '建造网格 [G]'"
            @click="command('grid')"
          >
            <Grid2x2 :size="16" />
          </button>
          <button
            title="供电覆盖　P"
            aria-label="供电覆盖"
            :class="{on: options.power}"
            @mouseenter="topTip = '供电覆盖 [P]'"
            @click="command('power')"
          >
            <BatteryCharging :size="18" />
          </button>
          <button
            title="配方与过滤标记　H"
            aria-label="配方与过滤标记"
            :class="{on: options.materials}"
            @mouseenter="topTip = '配方与过滤标记 [H]'"
            @click="options.materials = !options.materials"
          >
            <Tags :size="16" />
          </button>
          <i aria-hidden="true"></i>
          <button
            title="聚焦选区或全图　F"
            aria-label="聚焦"
            @mouseenter="topTip = '聚焦视图 [F]'"
            @click="command('focus')"
          >
            <Crosshair :size="16" />
          </button>
          <button title="操作指南" aria-label="操作指南" @mouseenter="topTip = '操作指南'" @click="command('help')">
            <HelpCircle :size="16" />
          </button>
          <button
            :title="ui.standalone ? '切换全屏' : ui.immersive ? '返回盒子' : '沉浸视图'"
            :aria-label="ui.standalone ? '切换全屏' : ui.immersive ? '返回盒子' : '沉浸视图'"
            @mouseenter="topTip = ui.standalone ? '切换全屏' : ui.immersive ? '返回盒子' : '沉浸全屏视图'"
            @click="command('immersive')"
          >
            <component :is="ui.immersive ? Minimize2 : Expand" :size="16" />
          </button>
        </div>
        <div v-if="sandbox && topTip" class="top-right-tip" aria-hidden="true">{{ topTip }}</div>
      </template>
    </ToolDock>
    <div class="wheel">
      <button
        class="w-btn hammer"
        :class="{on: ui.panel === 'options'}"
        data-tip="建造偏好"
        title="建造偏好"
        aria-label="建造偏好"
        @click="command('options')"
      >
        <Hammer :size="20" class="hammer-icon" fill="currentColor" />
        <Settings :size="13" :stroke-width="3" />
      </button>
      <button
        class="w-btn select"
        :class="{on: tool.mode === 'box'}"
        data-tip="框选 [V]"
        title="框选　V"
        aria-label="框选"
        @click="edit?.mode('box')"
      >
        <MousePointer2 :size="20" fill="currentColor" />
        <kbd>V</kbd>
      </button>
      <button
        class="w-btn stats"
        :class="{on: ui.panel === 'stats'}"
        data-tip="产能统计 [T]"
        title="产能统计　T"
        aria-label="产能统计"
        @click="command('stats')"
      >
        <ChartNoAxesCombined :size="21" />
        <kbd>T</kbd>
      </button>
      <button
        class="w-btn inventory"
        :class="{on: ui.panel === 'inventory'}"
        data-tip="物品清单 [E]"
        title="物品清单　E"
        aria-label="物品清单"
        @click="command('inventory')"
      >
        <svg width="24" height="24" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
          <path fill-rule="evenodd" d="M1.5 7 12 1l10.5 6v10L12 23 1.5 17Zm11.4 5.8v8.4L21 16.4V8Z" />
        </svg>
        <kbd>E</kbd>
      </button>
      <button
        class="w-btn library"
        :class="{on: ui.panel === 'file'}"
        data-tip="蓝图库 [0]"
        title="蓝图库　0"
        aria-label="工程文件"
        @click="command('open')"
      >
        <svg width="21" height="21" viewBox="0 0 21 21" fill="currentColor" aria-hidden="true">
          <path d="M1 12h8v8H1zM12 12h8v8h-8z" />
          <path d="M12 2h8v8h-8z" opacity=".45" />
          <path d="M9 6v4H1V2h6M3 5l2.8 3L11 1" stroke="currentColor" stroke-width="1.2" fill="none" />
        </svg>
        <kbd>0</kbd>
      </button>
      <button
        class="w-btn find"
        data-tip="截图"
        title="导出当前视图为 PNG"
        aria-label="拍摄当前视图"
        @click="command('photo')"
      >
        <Camera :size="12" :stroke-width="2.7" />
      </button>
      <button
        class="w-btn center"
        data-tip="导出游戏蓝图"
        title="导出游戏蓝图"
        aria-label="导出游戏蓝图"
        @click="command('export')"
      >
        <svg width="34" height="46" viewBox="0 0 34 46" fill="currentColor" aria-hidden="true">
          <circle cx="14.4" cy="2.9" r="1.1" />
          <circle cx="18.5" cy="6.4" r="1.3" />
          <circle cx="15.2" cy="10" r=".9" />
          <path
            fill-rule="evenodd"
            d="M10.7 14h12.6v2h-1.6v12l8 14q1.1 2.7-1.5 2.7H5.8q-2.6 0-1.5-2.7l8-14V16h-1.6Zm3.6 2v12.6l-3.4 6h12.2l-3.4-6V16Z"
          />
          <circle cx="16.7" cy="25" r=".8" />
          <circle cx="18.3" cy="31.5" r="1.5" />
        </svg>
      </button>
      <div class="clock" title="本地时间与本次编辑时长">
        {{ now.toLocaleTimeString('en-US', {hour: '2-digit', minute: '2-digit', hour12: true}) }}
        <br />
        <b>{{ elapsed }}</b>
      </div>
    </div>
  </div>
</template>

<style scoped lang="scss">
.bp-hud {
  position: absolute;
  inset: 0;
  pointer-events: none;
  --line: #5ce4ff;
  color: #edf9ff;
  &.red {
    --line: #ff7066;
  }
  &.green {
    --line: #5cf2b0;
  }
}
.project-strip,
.top-right,
.wheel,
.selection-controls {
  position: absolute;
  pointer-events: auto;
}
.project-strip {
  left: 3.1%;
  top: 8.25%;
  max-width: min(300px, 24%);
  display: flex;
  flex-direction: column;
  gap: 3px;
  align-items: flex-start;
  font-size: 11px;
  .name {
    display: flex;
    align-items: center;
    gap: 5px;
    font-weight: 700;
    font-size: 12px;
    max-width: 100%;
    white-space: nowrap;
    overflow: hidden;
  }
  .file-sync {
    display: flex;
    align-items: center;
    gap: 5px;
    background: rgb(4 20 38 / 0.67);
    color: #98ecfa;
    padding: 3px 7px;
    &.error,
    &.confirm,
    &.blocked {
      color: #ffd18d;
    }
    &.saved {
      color: #91f5ce;
    }
    i {
      width: 5px;
      height: 5px;
      background: currentColor;
      border-radius: 50%;
      box-shadow: 0 0 5px currentColor;
    }
    span {
      font-variant-numeric: tabular-nums;
    }
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 1px;
  }
  .meta button {
    display: grid;
    place-items: center;
    min-width: 20px;
    height: 19px;
    padding: 1px 5px;
    background: rgb(118 158 181 / 0.25);
    color: #d6eaf3;
    &:first-child {
      background: rgb(64 148 175 / 0.48);
    }
    &:disabled {
      opacity: 0.53;
    }
  }
  button:hover:not(:disabled) {
    color: #a9faff;
    background: rgb(90 173 201 / 0.3);
  }
}
.bp-perf {
  color: #bceeff;
  background: rgb(4 14 26 / 0.78);
  border-top: 1px solid rgb(112 198 236 / 0.24);
  font: 10.5px/1.6 var(--ds-font-mono);
  padding: 5px 7px;
  margin-top: 6px;
  width: 100%;
}
.top-right {
  top: -38px;
  left: 17px;
  display: flex;
  align-items: center;
  gap: 1px;
  padding: 4px;
  background: rgb(5 15 25 / 0.89);
  border-radius: 4px;
  z-index: 8;
  i {
    width: 1px;
    height: 17px;
    background: rgb(175 220 242 / 0.25);
    margin: 0 3px;
  }
  button {
    display: grid;
    place-items: center;
    width: 26px;
    height: 25px;
    color: #90b4cd;
    &.on {
      background: rgb(51 134 164 / 0.4);
      color: #b5f9ff;
    }
    &:hover {
      background: rgb(92 187 229 / 0.43);
      color: white;
    }
  }
}
.top-right-tip {
  position: absolute;
  top: -65px;
  left: 17px;
  white-space: nowrap;
  font-size: 11.5px;
  color: #f5feff;
  padding: 4px 8px;
  background: rgb(2 8 17 / 0.88);
  border-radius: 2px;
  z-index: 8;
}
.bp-changes {
  position: absolute;
  left: 0;
  bottom: 176px;
  width: 166px;
  font-size: 12px;
  font-weight: 600;
  display: flex;
  flex-direction: column;
  gap: 3px;
  > div {
    display: flex;
    align-items: center;
    gap: 7px;
    height: 39px;
    padding: 2px 9px 2px 4px;
    border: 1px solid rgb(118 208 242 / 0.28);
    border-left: 3px solid #88f0ff;
    text-shadow: 0 1px 3px #020f1e;
    box-shadow: 0 3px 12px rgb(0 10 24 / 0.42);
    background: linear-gradient(90deg, rgb(14 36 58 / 0.92), rgb(24 52 78 / 0.62));
    backdrop-filter: blur(8px);
  }
  > div > span:not(.bp-item) {
    flex: 1;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  b {
    font: 700 15px var(--ds-font-display);
    color: #9af8ff;
  }
  small {
    display: block;
    color: #88f4ff;
    font-size: 11px;
    font-weight: 600;
    &.out {
      color: var(--bp-gold);
    }
  }
}
.bp-arrival-enter-active,
.bp-arrival-leave-active,
.bp-arrival-move {
  transition:
    opacity 0.2s,
    transform 0.2s;
}
.bp-arrival-enter-from,
.bp-arrival-leave-to {
  opacity: 0;
  transform: translateX(-10px);
}
.hints {
  position: absolute;
  transform-origin: right top;
  right: 0;
  top: 29%;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 1px;
  text-shadow:
    0 1px 3px #010718,
    0 0 5px rgb(107 206 255 / 0.61);
  > div {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 162px;
    padding: 0 10px 0 3px;
    height: 26px;
    background: linear-gradient(to right, rgb(0 11 25 / 0.82), rgb(1 15 27 / 0.49));
    font-size: 11.5px;
    font-weight: 600;
    white-space: nowrap;
    color: #eefbff;
  }
  kbd {
    position: relative;
    display: grid;
    place-items: center;
    height: 20px;
    min-width: 20px;
    padding-inline: 4px;
    border: 1px solid #9addff;
    background: rgb(12 39 60 / 0.84);
    box-shadow: inset 0 0 6px rgb(95 176 211 / 0.32);
    color: #a5e4ff;
    font: 700 10px var(--ds-font-display);
    &.mouse {
      border: none;
      box-shadow: none;
      background: transparent;
      padding: 0;
      filter: drop-shadow(0 0 3px #4aabff);
      span {
        position: absolute;
        right: 1px;
        bottom: 1px;
        font-size: 8px;
        color: white;
      }
    }
    &.held {
      background: #98e5ff;
      color: #132738;
    }
  }
}
.aim,
.cursor,
.selection-box {
  position: absolute;
  z-index: 3;
}
.port-label {
  position: absolute;
  z-index: 4;
  width: 72px;
  font: 600 12px/22px var(--ds-font-display);
  text-align: center;
  background: rgb(3 19 36 / 0.86);
  border-bottom: 2px solid currentColor;
  transform-origin: 0 0;
  clip-path: polygon(5px 0, 100% 0, 100% 100%, 0 100%, 0 5px);
}
.selection-box {
  box-shadow:
    inset 0 0 24px rgb(58 218 255 / 0.38),
    0 0 10px rgb(58 218 255 / 0.35);
  background: rgb(42 198 255 / 0.14);
  border: 1.5px solid #88f6ff;
}
.aim {
  translate: -50% -50%;
  filter: drop-shadow(0 0 5px #18b4ff);
  color: #ffffff;
  &.failed {
    filter: drop-shadow(0 0 6px #ff3028);
  }
  span {
    position: absolute;
    bottom: -8px;
    right: -18px;
    color: #ff453a;
    font-weight: bold;
    font-size: 20px;
  }
}
.sorter-guide {
  position: absolute;
  display: flex;
  align-items: center;
  gap: 4px;
  pointer-events: none;
  text-align: center;
  color: #fff;
  z-index: 4;
  font-size: 10px;
  text-shadow: 0 1px 2px #0007;
  & > div {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-direction: column;
    position: relative;
    isolation: isolate;
    padding: 5px 4px;
    background: rgb(30 26 36 / 0.42);
    clip-path: polygon(6px 0, 100% 0, 100% calc(100% - 6px), calc(100% - 6px) 100%, 0 100%, 0 6px);
    backdrop-filter: blur(5px);
    &::before {
      content: '';
      position: absolute;
      inset: 0;
      z-index: -1;
      background:
        linear-gradient(135deg, transparent 4px, #d2d6db91 4px 5px, transparent 5.5px) top left/15px 15px no-repeat,
        linear-gradient(-45deg, transparent 4px, #d2d6db91 4px 5px, transparent 5.5px) bottom right/15px 15px no-repeat;
      border: 1px solid #dce4f06b;
      mask:
        linear-gradient(to right, #000 17%, transparent 26% 74%, #000 83%),
        linear-gradient(to bottom, #000 17%, transparent 25% 75%, #000 83%);
      mask-composite: intersect;
    }
  }
  strong {
    font-size: 11px;
    font-weight: 500;
  }
}
.sorter-direction {
  width: 73px;
  height: 84px;
  color: #ffd395;
  &.receiving {
    color: #bffbff;
  }
  &.unlinked {
    color: #fff;
  }
  i {
    display: block;
    width: 14px;
    height: 39px;
    background: currentColor;
    clip-path: polygon(50% 0, 100% 69%, 61% 69%, 61% 100%, 39% 100%, 39% 69%, 0 69%);
  }
}
.quick-filter {
  min-width: 123px;
  height: 91px;
  b {
    color: #ffcf96;
    font-weight: 500;
  }
  & > span {
    font-size: 9px;
    margin-bottom: 4px;
  }
  .choices {
    display: flex;
    gap: 5px;
    align-items: center;
    & > span {
      display: grid;
      place-items: center;
      width: 33px;
      height: 33px;
      color: #bab9c1;
      clip-path: polygon(5px 0, 100% 0, 100% 100%, 0 100%, 0 5px);
      &.chosen {
        background: #db996cef;
        color: #fff;
      }
      &.blank.chosen {
        background: #ffffff1a;
        border: 1px solid #dbc8b58c;
      }
    }
  }
}
.aim {
  .erase,
  .grade-marker,
  .ban {
    display: block;
    filter: drop-shadow(0 1px 2px #100e0eef);
  }
  .erase {
    color: #ff4f51;
  }
  .grade-marker {
    color: #8cee80;
  }
  .ban {
    position: static;
    font-size: 21px;
    color: #ff5149;
    font-weight: 800;
  }
  &:has(.ban, .erase, .grade-marker) {
    filter: none;
  }
}
.grade-notice {
  position: absolute;
  z-index: 5;
  pointer-events: none;
  font-size: 12px;
  font-weight: 650;
  color: #fff;
  text-shadow:
    0 1px 2px #050714,
    1px 1px 3px #010310;
  animation: grade-notice 1.08s linear both;
}
@keyframes grade-notice {
  from {
    opacity: 1;
    transform: translateY(0);
  }
  72% {
    opacity: 1;
  }
  to {
    opacity: 0;
    transform: translateY(-34px);
  }
}
.cursor.editing {
  gap: 3px;
  font-size: 12px;
  text-shadow:
    0 1px 1px #110b1f,
    0 0 2px #0c0d14;
  & > span {
    font-size: 12px;
    color: white;
  }
}
.cursor.connecting {
  align-items: center;
  gap: 2px;
  font-size: 12px;
  width: 108px;
  text-align: center;
  & > span {
    font-size: 9px;
    padding: 0;
    background: none;
    backdrop-filter: none;
  }
  & > strong {
    position: absolute;
    left: calc(50% + 15px);
    bottom: calc(100% + 35px);
    width: max-content;
    max-width: 136px;
    text-align: left;
    small {
      display: block;
      font-size: 9px;
      line-height: 1.3;
      margin-top: 6px;
      font-weight: 650;
    }
  }
  &.leftward > strong {
    left: auto;
    right: calc(50% + 13px);
    text-align: right;
  }
}

.build-pointer {
  position: absolute;
  z-index: 6;
  pointer-events: none;
  line-height: 1;
  filter: drop-shadow(0 1px 1px #291a0f) drop-shadow(0 0 1px #110d0a);
  svg {
    display: block;
  }
  .ring {
    translate: -50% -50%;
  }
  b {
    position: absolute;
    left: 5px;
    top: 2px;
    color: #57d4ff;
    font: 700 16px/1 var(--ds-font-display);
    text-shadow: 0 1px 2px #111622;
    &.end {
      color: #70dc37;
    }
    &.failed {
      color: #ff766e;
      left: 10px;
    }
  }
}

.cursor {
  max-width: 254px;
  display: flex;
  align-items: flex-start;
  flex-direction: column;
  gap: 5px;
  font-size: 13px;
  text-shadow:
    0 1px 4px #000,
    0 0 6px #10284b,
    0 0 2px #000;
  &.failed strong {
    color: #ff6c5c;
    text-shadow:
      0 0 3px #270000,
      1px 1px 2px #270000;
  }
  span {
    color: #e8fcff;
    font-size: 12px;
    font-weight: 550;
  }
  &.plain {
    background: linear-gradient(135deg, rgb(8 22 38 / 0.9), rgb(6 16 28 / 0.86));
    border: 1px solid rgb(116 208 242 / 0.36);
    border-left: 2.5px solid var(--line);
    clip-path: polygon(0 0, 100% 0, 100% calc(100% - 6px), calc(100% - 6px) 100%, 0 100%);
    backdrop-filter: blur(8px);
    padding: 6px 12px;
    gap: 2px;
  }
}
// 文字和数量不盖住锁定槽。四种提示沿用画布端点色，保持窄分栏下的可读尺寸。
.cursor[data-contact] {
  strong small {
    display: block;
    font-size: 11px;
    line-height: 16px;
  }
  --signal: #d5e9f8;
  &[data-contact='aim'] {
    --signal: #ffda93;
  }
  &[data-contact='locked'] {
    --signal: #76efff;
  }
  &[data-contact='ready'] {
    --signal: #94ffcd;
  }
  &[data-contact='blocked'] {
    --signal: #ff8c89;
    max-width: 180px;
  }
  max-width: 139px;
  gap: 1px;
  border-left: 2px solid var(--signal);
  padding: 4px 10px 4px 7px;
  background: linear-gradient(90deg, rgb(4 15 29 / 0.82), rgb(10 27 45 / 0.46));
  clip-path: polygon(0 0, 100% 0, 100% calc(100% - 5px), calc(100% - 5px) 100%, 0 100%);
  color: var(--signal);
  line-height: 16px;
  strong {
    font-size: 12px;
    color: inherit;
  }
  span {
    font-size: 11px;
  }
}
.selection-controls {
  left: 50%;
  transform: translateX(-50%);
  bottom: 187px;
  display: flex;
  align-items: center;
  gap: 3px;
  white-space: nowrap;
  font-size: 12px;
  padding: 4px 6px;
  z-index: 6;
  isolation: isolate;
  // 仅裁背景，弹出的选区显示设置保持可见、可点。
  &::before {
    content: '';
    position: absolute;
    inset: 0;
    z-index: -1;
    clip-path: polygon(7px 0, 100% 0, 100% calc(100% - 7px), calc(100% - 7px) 100%, 0 100%, 0 7px);
    background: rgb(6 13 23 / 0.79);
    backdrop-filter: blur(9px);
  }
  > span {
    padding: 0 10px 0 5px;
    color: #a8f6ff;
  }
  > button {
    height: 24px;
    padding: 0 9px;
    background: rgb(142 185 216 / 0.14);
    display: grid;
    place-items: center;
  }
  > button:hover,
  > button[aria-expanded='true'] {
    color: white;
    background: rgb(77 148 182 / 0.6);
  }
  > button[title='拆除选区']:hover {
    background: #a44740;
  }
}
.wheel {
  width: 187px;
  height: 187px;
  right: -18px;
  bottom: -18px;
  border-radius: 50%;
  border: 1.5px solid #a4e2ef;
  background: linear-gradient(135deg, rgb(46 68 99 / 0.46), rgb(24 43 60 / 0.49));
  backdrop-filter: blur(9px);
  box-shadow: inset 3px 3px 13px rgb(119 200 229 / 0.16);
}
.w-btn {
  position: absolute;
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 50%;
  border: 1.2px solid rgb(191 228 246 / 0.6);
  background: rgb(201 215 237 / 0.06);
  color: white;
  transition:
    background 0.12s,
    border-color 0.12s;
  svg {
    filter: drop-shadow(0 1px 1px #02112680);
  }
  kbd {
    display: none;
  }
  &[data-tip]:hover::after {
    content: attr(data-tip);
    position: absolute;
    bottom: calc(100% + 7px);
    left: 50%;
    translate: -50% 0;
    padding: 3px 8px;
    font-size: 11px;
    font-weight: 600;
    color: #edfaff;
    background: linear-gradient(180deg, rgb(8 24 42 / 0.96), rgb(5 15 28 / 0.96));
    border: 1px solid rgb(120 220 255 / 0.58);
    border-left: 2.5px solid #7eeeff;
    white-space: nowrap;
    pointer-events: none;
    z-index: 20;
  }
  &:hover,
  &.on {
    background: rgb(118 209 241 / 0.37);
    border-color: #e6fcff;
  }
  &.hammer {
    left: 27px;
    top: 28px;
    .hammer-icon {
      margin: -3px -5px 0 0;
      transform: scaleX(-1);
    }
    svg + svg {
      position: absolute;
      left: 7px;
      bottom: 7px;
    }
  }
  &.select {
    left: 72px;
    top: 10px;
  }
  &.stats {
    left: 117px;
    top: 28px;
  }
  &.inventory {
    left: 10px;
    top: 72px;
  }
  &.library {
    left: 27px;
    top: 118px;
  }
  &.find {
    left: 135px;
    top: 108px;
    width: 24px;
    height: 24px;
  }
  &.center {
    width: 70px;
    height: 70px;
    left: 57px;
    top: 57px;
    border: 2.4px solid #bbf1f6bc;
    background: rgb(15 28 45 / 0.22);
    &:hover {
      background: rgb(154 231 249 / 0.23);
    }
  }
  &.stats,
  &.find,
  &.center {
    &[data-tip]:hover::after {
      left: auto;
      right: 0;
      translate: 0 0;
    }
  }
}
.clock {
  position: absolute;
  right: 25px;
  bottom: 24px;
  text-align: right;
  font: 600 10px/1.21 var(--ds-font-display);
  color: white;
  text-shadow: 0 1px 3px #020a18;
  b {
    font-size: 12px;
    color: #c5f9ff;
    text-shadow: 0 0 6px #56c7edaa;
  }
}
</style>
