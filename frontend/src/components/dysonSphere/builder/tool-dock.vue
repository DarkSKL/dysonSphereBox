<script setup lang="ts">
import {computed} from 'vue'
import {Check, Filter, Link, X} from '@lucide/vue'
import {groups, info} from '../../../packages/blueprint-builder/catalog'
import {dockScale as fitDock} from '../../../packages/blueprint-builder/sorter-hud'
import {stockLeft} from '../../../packages/blueprint-builder/inventory'
import {watts} from '../../../packages/blueprint-builder/production'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import ItemIcon from './item-icon.vue'

// =============== 双层建造栏 ===============
// 上方快速建造，下方功能分组。按本地偏好显示试算余量或已放置数，能量条按规划发电和负荷计算。
const {hud, ui, tool, options, work, ledger, edit, command} = useBuilder()
const dockScale = computed(() => fitDock(ui))
const keyScale = computed(() => Math.min(1.32, Math.max(1, 1 / (ui.scale * dockScale.value))))
const sandbox = defineModel<boolean>('sandbox', {default: false})
const categories = [
  ...groups,
  {key: '0', title: '蓝图库'},
  {key: 'U', title: '升级模式'},
  {key: 'X', title: '拆除模式'},
]
const modes = ['single', 'area', 'chain'] as const
const stepArrow = 'M16 3 28 16H20V19H12V16H4ZM12 21H20V24H12ZM12 26H20V27H12ZM8 29H24V31H8Z'
const families = ['building', 'belt', 'arm'] as const
const editing = computed(() => tool.mode === 'upgrade' || tool.mode === 'remove')
const title = computed(() => {
  if (tool.mode === 'select' && hud.camera.distance > 300) return '全球视角'
  switch (tool.mode) {
    case 'remove':
      return '拆除模式'
    case 'upgrade':
      return tool.grade === 1 ? '升级模式' : '降级模式'
    case 'box':
      return '框选模式'
    case 'paste':
      return '蓝图粘贴'
    case 'move':
      return '移动选区'
    default:
      return '建造模式'
  }
})
const active = computed(() =>
  tool.mode === 'remove' ? 11 : tool.mode === 'upgrade' ? 10 : ui.panel === 'file' ? 9 : hud.group,
)
const capacity = computed(() => Math.max(ledger.value.draw, ledger.value.supply, 1))
const powerDeficit = computed(() => ledger.value.draw > ledger.value.supply + 1)
const collapsed = computed(() => !editing.value && hud.group < 0)
const chaining = computed(() => editing.value && !!hud.pointer?.shift)
function choose(i: number) {
  if (i === 9) command('open')
  else if (i > 9) edit.value?.mode(active.value === i ? 'select' : i === 10 ? 'upgrade' : 'remove')
  else edit.value?.category(i)
}
function changeScope(i: number) {
  tool.scope = modes[i]
  edit.value?.preview()
}
function toggle(k: (typeof families)[number]) {
  tool.include[k] = !tool.include[k]
  edit.value?.preview()
}
function resetFilter() {
  edit.value?.setFilter(0)
}
function toggleGrade() {
  tool.grade = tool.grade === 1 ? -1 : 1
  edit.value?.preview()
}
</script>

<template>
  <!-- ~ 戴森球风格双层建造栏 -->
  <!-- * 说明：根据实录的两种栏高排列工具。角标随备料试算切换，功率显示图纸内供需 -->
  <!-- * 交互：数字切类，F1 至 F10 选定物品，U 和 X 进入升级或拆除模式 -->
  <div
    class="bp-dock"
    :style="{scale: dockScale, '--key-scale': keyScale}"
    :class="{demolish: tool.mode === 'remove', upgrade: tool.mode === 'upgrade', collapsed}"
  >
    <div v-if="!collapsed || tool.mode !== 'select'" class="mode-name">
      <span>{{ title }}</span>
    </div>
    <!-- * 固定过滤按钮，鼠标移到工具栏时保留已选端点 -->
    <button
      v-if="tool.mode === 'arm'"
      class="arm-filter"
      aria-label="设置分拣器建造过滤"
      title="左键选择过滤物品，右键清除过滤"
      @click="command('filter')"
      @contextmenu.stop.prevent="resetFilter"
    >
      <ItemIcon v-if="tool.filter" :id="tool.filter" :size="23" />
      <Filter v-else :size="15" />
      <span>{{ tool.filter ? info(tool.filter).name : '过滤' }}</span>
      <kbd>Tab</kbd>
    </button>
    <div class="wedge"></div>
    <button class="tag" title="沙盒工具" aria-label="沙盒工具" :aria-expanded="sandbox" @click="sandbox = !sandbox">
      <span>沙盒工具</span>
    </button>
    <slot name="sandbox" />
    <div v-if="editing" class="tools upper">
      <button
        v-for="(mode, i) in modes"
        :key="mode"
        class="tile"
        :class="{lit: tool.scope === mode || (chaining && i === 2)}"
        :aria-label="['单点', '范围', '连锁'][i]"
        :title="['单点', '范围（+ / − 调整大小）', '连锁'][i]"
        @click="changeScope(i)"
      >
        <Link v-if="i === 2" :size="22" aria-hidden="true" />
        <svg v-else viewBox="0 0 28 28" width="25" height="25" aria-hidden="true">
          <path v-if="i === 0" fill="currentColor" d="M21 3 6 15l5 2-4 7 3 1.5 4-7 5 2z" />
          <path
            v-else
            fill="none"
            stroke="currentColor"
            d="M5 1v26M11 1v26M17 1v26M23 1v26M1 5h26M1 11h26M1 17h26M1 23h26"
          />
        </svg>
        <kbd>{{ i === 2 ? 'SHIFT' : 'F' + (i + 1) }}</kbd>
      </button>
      <button
        v-if="tool.mode === 'upgrade'"
        class="tile grade"
        :aria-label="tool.grade === 1 ? '切换为降级' : '切换为升级'"
        title="切换升级或降级　↑ / ↓"
        @click="toggleGrade"
      >
        <svg
          viewBox="0 0 32 32"
          width="23"
          height="23"
          fill="currentColor"
          aria-hidden="true"
          :style="{rotate: tool.grade < 0 ? '180deg' : '0deg'}"
        >
          <path :d="stepArrow" />
        </svg>
        <kbd>▲ / ▼</kbd>
        <em>{{ tool.grade === 1 ? '+1' : '−1' }}</em>
      </button>
      <div class="families">
        <button v-for="(k, i) in families" :key="k" :aria-pressed="tool.include[k]" @click="toggle(k)">
          <span class="tick" :class="{on: tool.include[k]}">
            <Check v-if="tool.include[k]" :size="16" :stroke-width="3" />
          </span>
          {{ ['建筑设施', '传送带', '分拣器'][i] }}
        </button>
      </div>
    </div>
    <div v-else-if="hud.group >= 0" class="tools upper">
      <button
        v-for="(id, i) in groups[hud.group]?.items"
        :key="id"
        class="tile part"
        :class="{lit: tool.item === id}"
        :aria-pressed="tool.item === id"
        :aria-keyshortcuts="'F' + (i + 1)"
        :data-item="id"
        :aria-label="info(id).name"
        :data-bp-item="id"
        @click="edit?.part(id)"
      >
        <ItemIcon :id="id" :size="32" />
        <kbd>F{{ i + 1 }}</kbd>
        <em :title="options.stock ? '实录备料试算，图中已放置 ' + (work.counts.get(id) || 0) : '图中已放置'">
          {{ options.stock ? stockLeft(id, work.counts.get(id) || 0) : work.counts.get(id) || 0 }}
        </em>
      </button>
    </div>

    <!-- ~ 建造分类 -->
    <!-- * 依赖：九个分类和三个编辑入口的位置固定；分类图形随选中态发光，建筑区与编辑区之间保留细分隔线 -->
    <div class="tools lower">
      <template v-for="(g, i) in categories" :key="g.key">
        <button
          class="tile"
          :class="{lit: active === i, blueprint: i === 9, up: i === 10, cross: i === 11}"
          :data-key="g.key"
          :aria-label="g.title"
          :aria-pressed="active === i"
          @click="choose(i)"
        >
          <svg v-if="i === 10" viewBox="0 0 32 32" width="24" height="24" fill="currentColor" aria-hidden="true">
            <path :d="stepArrow" />
          </svg>
          <X v-else-if="i === 11" :size="24" :stroke-width="3.6" />
          <svg v-else viewBox="0 0 32 32" fill="currentColor" width="23" height="23" aria-hidden="true">
            <path v-if="i === 0" d="M12 2h8l-4 10 9-3L12 30l3-14-7 2z" />
            <path v-if="i === 1" d="M8 2l9 5 5 7-7-3-10 17-3-2L13 9 4 7zM27 12v17H9z" />
            <path
              v-if="i === 2"
              d="M2 21L20 3m-8 26L30 11M6 25l7-7m2-2l5-5m2-2l4-4"
              fill="none"
              stroke="currentColor"
              stroke-width="2.5"
            />
            <path
              v-if="i === 3"
              d="M1 27V9l6-5h18l6 5v18h-5V12H6v15zM8 15h16v2H8zm0 4h16v2H8zm0 4h16v2H8zm0 4h16v1H8z"
            />
            <path
              v-if="i === 4"
              fill-rule="evenodd"
              d="M1 29v-3h2V11l8 4v-4l6 4V6h4v10h3V4h4v22h2v3zM7 18v5h2v-5zm6 0v5h2v-5zM16 1h9v2h-9z"
            />
            <g v-if="i === 5" fill="none" stroke="currentColor" stroke-width="1.6">
              <circle cx="16" cy="16" r="13" stroke-dasharray="32 9" />
              <circle cx="6" cy="25" r="4" fill="currentColor" />
              <circle cx="26" cy="7" r="4" fill="currentColor" />
            </g>
            <path v-if="i === 6" d="M1 12L29 2l2 5-13 9H7l-2 4-4-1zm9 6h7l4 10H5zm12-3l7-3 2 5q-2 8-7 9l-4-5z" />
            <g v-if="i === 7">
              <path d="M4 16A12 12 0 0121 5l-5 5-3-1-4 8 3 2-6 6zm24 0A12 12 0 0111 27l6-6 3 1 4-9-3-1 5-5z" />
              <path d="M2 30L30 2" stroke="currentColor" stroke-width="3" />
            </g>
            <path
              v-if="i === 8"
              d="M2 4h12v5H2zm14 0h14v5H16zM6 11h12v5H6zm14 0h10v5H20zM2 18h12v5H2zm14 0h12v5H16zM6 25h19v4H6z"
            />
            <path
              v-if="i === 9"
              fill-rule="evenodd"
              d="M4 4l3-3h21v25h-3V6H7v2h16v22L4 27zM9 12v2l10 1v-2zm0 4v2l8 1v-2z"
            />
          </svg>
          <kbd>{{ g.key }}</kbd>
          <span class="tile-name">{{ g.title }} ({{ g.key }})</span>
        </button>
      </template>
    </div>

    <!-- ~ 电网供需 -->
    <!-- * 交互：打开产能和耗电统计；青条表示规划发电，琥珀条表示用电负载，入不敷出时转红告警 -->
    <button
      aria-label="查看电力与产能"
      class="energy"
      :class="{deficit: powerDeficit}"
      :title="
        '规划发电 ' + watts(ledger.supply) + '　用电 ' + watts(ledger.draw) + (powerDeficit ? '（供电不足）' : '')
      "
      @click="command('stats')"
    >
      <b>ϟ</b>
      <span class="energy-track">
        <i class="supply" :style="{width: (100 * ledger.supply) / capacity + '%'}"></i>
        <i class="draw" :style="{width: (100 * ledger.draw) / capacity + '%'}"></i>
      </span>
      <strong>{{ watts(ledger.draw) }}</strong>
      <small>{{ powerDeficit ? '!' : '∞' }}</small>
    </button>
  </div>
</template>

<style scoped lang="scss">
.bp-dock {
  --active: 162 214 245;
  position: absolute;
  width: 610px;
  height: 126px;
  transform-origin: 322px 100%;
  left: calc(50% - 322px);
  bottom: 0;
  pointer-events: none;
  color: #fff;
  &.demolish {
    --active: 255 109 92;
  }
  &.upgrade {
    --active: 114 241 170;
  }
  &.collapsed {
    height: 70px;
  }
  button {
    pointer-events: auto;
  }
}
.wedge {
  position: absolute;
  inset: 0;
  border-radius: 12px 12px 0 0;
  clip-path: polygon(
    0 100%,
    36px 7px,
    40px 2px,
    45px 0,
    calc(100% - 45px) 0,
    calc(100% - 40px) 2px,
    calc(100% - 36px) 7px,
    100% 100%
  );
  background: linear-gradient(110deg, rgb(53 68 91 / 0.7), rgb(47 60 80 / 0.57));
  backdrop-filter: blur(8px);
  pointer-events: auto;
  &::before {
    content: '';
    position: absolute;
    top: 0;
    left: 38px;
    height: 100%;
    width: 33px;
    border-left: 4px solid rgb(255 255 255 / 0.88);
    border-top-right-radius: 9px;
    background: rgb(213 222 231 / 0.26);
    transform: skewX(-17deg);
    transform-origin: top left;
  }
}
.collapsed .wedge {
  clip-path: polygon(
    17px 100%,
    36px 7px,
    40px 2px,
    45px 0,
    calc(100% - 45px) 0,
    calc(100% - 40px) 2px,
    calc(100% - 36px) 7px,
    calc(100% - 17px) 100%
  );
}
.demolish .wedge {
  background: linear-gradient(115deg, rgb(91 41 64 / 0.72), rgb(62 39 61 / 0.66));
}
.upgrade .wedge {
  background: linear-gradient(115deg, rgb(48 74 77 / 0.72), rgb(38 67 80 / 0.63));
}
.tag {
  position: absolute;
  left: 30px;
  top: 0;
  width: 34px;
  height: 70px;
  display: grid;
  place-items: center;
  transform: skewX(-17deg);
  color: white;
  &:hover,
  &[aria-expanded='true'] {
    background: rgb(217 248 255 / 0.2);
  }
  span {
    font-size: 13px;
    font-weight: 700;
    letter-spacing: 1px;
    white-space: nowrap;
    position: absolute;
    transform: rotate(-90deg);
  }
}
.mode-name {
  position: absolute;
  top: -51px;
  left: calc(50% + 17px);
  transform: translateX(-50%);
  font: 700 20px/28px var(--ds-font-ui);
  letter-spacing: 1px;
  color: #ffecbc;
  text-shadow:
    0 0 2px #ffbd73,
    0 0 8px #ff8a37,
    0 0 20px #ff933880;
}
.arm-filter {
  position: absolute;
  transform-origin: right center;
  scale: var(--key-scale);
  right: 27px;
  top: -49px;
  display: flex;
  align-items: center;
  gap: 6px;
  height: 29px;
  color: white;
  font-size: 11px;
  padding-inline: 10px;
  background: rgb(5 13 24 / 0.68);
  border-radius: 3px;
  span {
    max-width: 110px;
    white-space: nowrap;
    text-overflow: ellipsis;
    overflow: hidden;
  }
  kbd {
    font-weight: 700;
    color: #f7c07e;
  }
  &:hover {
    background: rgb(53 103 128 / 0.87);
  }
}
.tools {
  position: absolute;
  display: flex;
  align-items: center;
  pointer-events: auto;
}
.upper {
  // 在窄分栏放大上排十个槽，保持选中底边和上下两排之间的分隔。
  scale: calc(0.6 + var(--key-scale) * 0.4);
  transform-origin: 193px 50%;
  left: 129px;
  top: 14px;
  height: 35px;
  gap: 4px;
  &::after {
    content: '';
    position: absolute;
    top: 45px;
    left: -4px;
    height: 1px;
    width: 393px;
    background: rgb(253 253 255 / 0.11);
  }
}
.lower {
  left: 93px;
  bottom: 26px;
  height: 31px;
  gap: 8px;
}
.tile {
  --fill: rgb(173 197 216 / 0.13);
  --line: rgb(207 238 255 / 0.21);
  --cut: polygon(5px 0, 100% 0, 100% 100%, 0 100%, 0 5px);
  position: relative;
  isolation: isolate;
  display: grid;
  place-items: center;
  flex: none;
  height: 35px;
  width: 35px;
  color: white;
  &::before,
  &::after {
    content: '';
    position: absolute;
    inset: 0;
    clip-path: var(--cut);
    background: linear-gradient(155deg, var(--fill), rgb(104 141 173 / 0.05));
    z-index: -2;
  }
  &::after {
    z-index: -1;
    background: linear-gradient(150deg, var(--line), transparent 56%);
    clip-path: polygon(5px 0, 100% 0, 100% 1.2px, 5.4px 1.2px, 1.2px 5.4px, 1.2px 100%, 0 100%, 0 5px);
  }
  &.blueprint {
    --fill: rgb(92 106 255 / 0.57);
    --line: #8da1ff;
  }
  &.up {
    --fill: rgb(44 163 112 / 0.46);
    --line: #70ca94;
  }
  &.cross {
    --fill: rgb(167 81 71 / 0.55);
    --line: #d48b78;
  }
  &.lit,
  &:hover,
  &:focus-visible {
    --fill: rgb(var(--active) / 0.63);
    --line: rgb(var(--active));
    &::before {
      background: linear-gradient(150deg, var(--fill), rgb(var(--active) / 0.34));
    }
    &::after {
      background: linear-gradient(135deg, #fcffff, var(--line) 40%, transparent 79%);
    }
  }
  &:hover {
    filter: brightness(1.23);
  }
  kbd,
  em {
    position: absolute;
    right: -1px;
    pointer-events: none;
    font: 700 calc(9px * var(--key-scale)) / 1.08 var(--ds-font-display);
    color: white;
    text-shadow:
      0 1px 3px #02111e,
      0 0 2px #001118;
  }
  kbd {
    top: calc(4px - 7px * var(--key-scale));
  }
  em {
    bottom: -1px;
    right: 0;
    font-size: calc(10px * var(--key-scale));
    color: #affaff;
    text-shadow:
      0 0 2px #067b9f,
      0 0 4px #277fbd,
      0 1px 3px #02111e;
  }
  .tile-name {
    visibility: hidden;
    position: absolute;
    bottom: calc(100% + 6px);
    left: 50%;
    transform: translateX(-50%);
    background: rgb(1 6 11 / 0.92);
    border: 1px solid #bbf5ff;
    font: 650 11.5px/24px var(--ds-font-ui);
    padding: 0 6px;
    white-space: nowrap;
    border-radius: 3px;
  }
  &:hover .tile-name,
  &:focus-visible .tile-name {
    visibility: visible;
  }
}
// 持有的工具保持亮边与下沿指示，悬停相邻工具只提亮背景。热键切换和点击共享选中状态。
.part {
  transition:
    background-color 100ms,
    box-shadow 100ms;
  &.lit {
    border-radius: 2px;
    background: linear-gradient(155deg, rgb(53 197 253 / 0.56), rgb(19 72 104 / 0.91));
    box-shadow:
      inset 0 0 0 1.25px #9bedff,
      inset 0 -4px 8px #00d9ff4d,
      0 0 10px #39c9ff7d;
    &::before {
      inset: auto 5px -4px;
      height: 2px;
      background: #89f6ff;
      clip-path: none;
      box-shadow: 0 0 5px #16ddff;
    }
    kbd {
      color: #082840;
      text-shadow: none;
      background: #bef7ff;
      padding: 0 2px;
      border-radius: 1px;
    }
    em {
      color: #fff;
    }
  }
}
.lower .tile {
  width: 31px;
  height: 31px;
}
.families {
  display: flex;
  gap: 14px;
  position: absolute;
  left: 194px;
  button {
    display: flex;
    gap: 5px;
    align-items: center;
    white-space: nowrap;
    font-size: 12px;
  }
  button:hover {
    color: #acf7ff;
  }
  .tick {
    width: 13px;
    height: 13px;
    display: grid;
    place-items: center;
    border: 1px solid #e9ecef;
    background: rgb(255 255 255 / 0.13);
  }
  .tick.on {
    background: rgb(255 255 255 / 0.43);
    color: #fff;
    svg {
      transform: translate(-1px, -4px);
    }
  }
}
.grade {
  --fill: rgb(61 151 117 / 0.42);
  color: #67ffc0;
  svg {
    transform: translate(-2px, 1px);
    filter: drop-shadow(0 0 4px #5ef2a347);
  }
  kbd {
    font-size: 8px;
  }
  em {
    color: currentColor;
  }
}
.energy {
  position: absolute;
  bottom: 0;
  left: 101px;
  width: 473px;
  height: 18px;
  display: flex;
  align-items: center;
  gap: 8px;
  color: #ffd693;
  font: 650 11px/14px var(--ds-font-display);
  white-space: nowrap;
  &:hover {
    filter: brightness(1.13);
  }
  b {
    font-size: 12px;
    border: 1px solid currentColor;
    line-height: 11px;
    width: 9px;
  }
  strong {
    font-weight: 700;
    min-width: 39px;
  }
  small {
    width: 21px;
    text-align: center;
    line-height: 17px;
    background: rgb(221 242 251 / 0.22);
    font-size: 15px;
    color: #cde5ed;
  }
  &.deficit {
    color: #ff9b8a;
    small {
      color: #ffa99a;
    }
    .draw {
      background: #eb8172;
    }
  }
}
.energy-track {
  flex: 1;
  height: 14px;
  position: relative;
  background: rgb(0 6 13 / 0.54);
  box-shadow: inset 0 0 0 0.8px rgb(228 232 247 / 0.18);
  .supply,
  .draw {
    position: absolute;
    left: 0;
  }
  .supply {
    top: 0;
    height: 3px;
    background: #89efff;
    box-shadow: 0 0 7px #308bff;
  }
  .draw {
    bottom: 0;
    height: 9px;
    background: linear-gradient(180deg, #fff6e1, #ffe1a2);
    box-shadow: 0 0 5px #e189405e;
  }
}
</style>
