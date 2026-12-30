<script setup lang="ts">
import {computed, onBeforeUnmount, ref} from 'vue'
import {Eye, EyeOff, Check, Minus} from '@lucide/vue'
import {isBelt} from '../../../packages/blueprint-builder/catalog'
import {canAnimate, changeDisplay, displayOptions, Motion} from '../../../packages/blueprint-builder/display'
import type {Entity} from '../../../packages/blueprint-builder/types'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'

// =============== 设备局部显示设置 ===============
// 小窗和完整面板共用。一次连带调整只生成一条撤销记录，不触碰相机、原生参数或本机总开关。
const emit = defineEmits<{open: []}>()
const props = defineProps<{node?: Entity}>()
const {work, selected, options, ui} = useBuilder()
const active = ref(false)
const above = ref(false)
const scope = ref<'single' | 'line' | 'type'>('single')
const trigger = ref<HTMLButtonElement>()
const menu = ref<HTMLDivElement>()
const belt = computed(() => isBelt(props.node))
const targets = computed(() => {
  if (!active.value) return []
  const w = work.value
  const source = props.node
  if (!source) return selected.value
  if (scope.value === 'line') return w.chain(source)
  if (scope.value === 'type') return [...w.nodes.values()].filter((n) => n.item === source.item)
  return [source]
})
const rows = computed(() =>
  displayOptions.map((row) => {
    const applicable = row.bit === Motion ? targets.value.filter(canAnimate) : targets.value
    const count = applicable.reduce((sum, n) => sum + Number(!((n.plan?.hidden ?? 0) & row.bit)), 0)
    return {...row, applicable, checked: count === 0 ? false : count === applicable.length ? true : ('mixed' as const)}
  }),
)
function close() {
  active.value = false
  document.removeEventListener('pointerdown', outside, true)
  document.removeEventListener('keydown', keydown, true)
}
function outside(event: PointerEvent) {
  const target = event.target as Node
  if (!trigger.value?.contains(target) && !menu.value?.contains(target)) close()
}
function keydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  e.stopPropagation()
  close()
  trigger.value?.focus({preventScroll: true})
}
function toggle() {
  if (active.value) return close()
  above.value =
    !props.node || window.innerHeight - (trigger.value?.getBoundingClientRect().bottom ?? 0) < ui.scale * 188
  emit('open')
  active.value = true
  document.addEventListener('pointerdown', outside, true)
  document.addEventListener('keydown', keydown, true)
}
function change(row: (typeof rows.value)[number]) {
  const put = changeDisplay(row.applicable, row.bit, row.checked !== true)
  if (put.length)
    work.value.commit({put, remove: [], displayOnly: true, label: (row.checked === true ? '关闭' : '开启') + row.label})
}
onBeforeUnmount(close)
</script>

<template>
  <!-- ~ 建筑显示菜单 -->
  <!-- * 交互：先确定范围，再切换单项。横杠表示当前范围内的选择不一致 -->
  <!-- * 边界：连带只选同级连续段，在汇流处停止。关闭本机总开关时可保留局部选择 -->
  <button
    class="bp-view-trigger"
    ref="trigger"
    :title="node ? '建筑显示设置' : '选区显示设置'"
    :aria-label="node ? '建筑显示设置' : '选区显示设置'"
    :aria-expanded="active"
    @click="toggle"
  >
    <svg
      v-if="node && !node.plan?.hidden"
      width="13"
      height="14"
      viewBox="0 0 16 16"
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      stroke-width="1.6"
    >
      <path d="M6 14H2V2h11v2M4 5h5M4 8h3M4 11h3M8 6l6 8M14 6l-6 8" />
    </svg>
    <component v-else :is="node?.plan?.hidden ? EyeOff : Eye" :size="14" />
  </button>
  <div
    v-if="active"
    ref="menu"
    class="display-menu"
    :class="{above, group: !node}"
    @pointerdown.stop
    @contextmenu.prevent.stop="close"
  >
    <div v-if="node" class="display-scope">
      <button :class="{on: scope === 'single'}" @click="scope = 'single'">{{ belt ? '当前带段' : '当前建筑' }}</button>
      <button
        v-if="belt"
        title="选中连续同级传送带，遇汇流停止"
        :class="{on: scope === 'line'}"
        @click="scope = 'line'"
      >
        整条带
      </button>
      <button :class="{on: scope === 'type'}" @click="scope = 'type'">同型号</button>
    </div>
    <div v-else class="group-title">选区显示设置</div>
    <button
      v-for="row in rows"
      :key="row.key"
      class="display-option"
      :title="row.text"
      role="checkbox"
      :aria-label="row.label"
      :aria-checked="row.checked"
      :disabled="!row.applicable.length"
      @click="change(row)"
    >
      <i>
        <Check v-if="row.checked === true" :size="12" />
        <Minus v-else-if="row.checked" :size="11" />
      </i>
      {{ row.label }}
      <span v-if="!row.applicable.length">静态模型</span>
      <span v-else-if="!options[row.key]">全局已关</span>
    </button>
    <div class="display-caption">作用于 {{ targets.length }} 个对象　·　随工程保存</div>
  </div>
</template>

<style scoped lang="scss">
.builder-viewport .display-menu {
  position: absolute;
  z-index: 6;
  top: 26px;
  right: 0;
  min-width: 218px;
  padding: 9px;
  background: linear-gradient(155deg, rgb(10 24 40 / 0.96), rgb(6 14 26 / 0.97));
  border: 1px solid rgb(120 214 246 / 0.56);
  box-shadow:
    0 10px 26px rgb(0 5 15 / 0.72),
    inset 0 0 16px rgb(56 174 224 / 0.12);
  clip-path: polygon(8px 0, 100% 0, 100% calc(100% - 8px), calc(100% - 8px) 100%, 0 100%, 0 8px);
  backdrop-filter: blur(12px);
  cursor: default;
  &.above {
    top: auto;
    bottom: 28px;
  }
  &.group {
    right: 42px;
    bottom: 44px;
  }
  .group-title {
    font-weight: 650;
    color: #c2f4ff;
    margin: 0 3px 6px;
    padding-left: 6px;
    border-left: 2px solid var(--bp-cyan);
    font-size: 12px;
  }
  button {
    height: 24px;
    white-space: nowrap;
    display: flex;
    align-items: center;
    justify-content: center;
    color: #d4f5ff;
  }
  .display-scope {
    display: flex;
    gap: 2px;
    margin-bottom: 6px;
    button {
      flex: 1;
      padding: 0 6px;
      background: rgb(28 52 76 / 0.64);
      border: 1px solid rgb(116 196 232 / 0.24);
      color: #a9c7dc;
      font-size: 11px;
    }
    button.on {
      background: linear-gradient(180deg, rgb(38 140 180 / 0.9), rgb(24 102 138 / 0.94));
      border-color: rgb(134 234 255 / 0.65);
      color: #ffffff;
    }
  }
  .display-option {
    width: 100%;
    height: 28px;
    justify-content: flex-start;
    font-size: 12px;
    gap: 8px;
    padding: 0 6px;
    i {
      width: 14px;
      height: 14px;
      border: 1px solid rgb(124 202 234 / 0.52);
      background: rgb(5 14 27 / 0.85);
      display: grid;
      place-content: center;
      color: #ffffff;
    }
    &[aria-checked='true'] i {
      border-color: #8cf2ff;
      background: linear-gradient(135deg, #3ec4ea, #1a7aa6);
      box-shadow: 0 0 6px rgb(74 220 255 / 0.45);
    }
    &:disabled {
      opacity: 0.5;
    }
    &:hover:not(:disabled) {
      color: #ffffff;
      background: rgb(46 138 184 / 0.26);
    }
    span {
      margin-left: auto;
      color: var(--bp-gold);
      font-size: 11px;
    }
  }
  .display-caption {
    color: #93b3c9;
    font-size: 11px;
    border-top: 1px solid rgb(114 190 226 / 0.26);
    padding: 6px 3px 0;
    margin-top: 5px;
  }
}
</style>
