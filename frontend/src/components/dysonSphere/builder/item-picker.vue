<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {ChevronLeft, ChevronRight, Search} from '@lucide/vue'
import {
  info,
  isArm,
  isStation,
  itemOrder,
  matchesItem,
  materials,
  recipeOrder,
  recipes,
} from '../../../packages/blueprint-builder/catalog'
import {clamp} from '../../../packages/blueprint-builder/planet'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import ItemIcon from './item-icon.vue'
import PanelFrame from './panel-frame.vue'

// =============== 游戏配方 / 物品选取 ===============
// 使用图鉴 GridIndex 的页、行、列，未开放或不适合当前机型的格子保持空白。搜索时才将匹配项连续排布。
const {ui, picker, choose, cancel, chosen} = useBuilder()
const selected = picker.value!
const formula = selected.mode === 'recipe'
const words = ref('')
const icon = (id: number) => (formula ? (recipes.get(id)?.outputs[0]?.id ?? 0) : id)
const name = (id: number) => (formula ? (recipes.get(id)?.name ?? '') : info(id).name)
const order = (id: number) =>
  formula ? (recipeOrder.get(id) ?? itemOrder.get(icon(id)) ?? 0) : (itemOrder.get(id) ?? 0)
const ids = selected.items ?? materials().map((o) => o.id)
const tab = ref(Math.max(1, Math.floor(order(selected.value || ids[0]) / 1000)) === 2 ? 2 : 1)
const hover = ref(0)
const focus = computed(() => hover.value || selected.value || 0)
const compact = !selected.grid && !!selected.items && selected.items.length < 12
const size = compact ? 440 : 518
const cells = computed(() => {
  const q = words.value.trim().toLowerCase()
  if (q) return ids.filter((id) => matchesItem(icon(id), q, formula ? id : undefined))
  if (compact) return ids
  const list = Array<number>(112).fill(0)
  const extra: number[] = []
  for (const id of ids) {
    const i = order(id)
    if ((Math.floor(i / 1000) || 1) !== tab.value) continue
    const n = (Math.floor((i % 1000) / 100) - 1) * 14 + (i % 100) - 1
    if (n < 0 || n > 111 || list[n]) extra.push(id)
    else list[n] = id
  }
  for (const id of extra) {
    const first = list.lastIndexOf(0)
    if (first === -1) list.push(id)
    else list[first] = id
  }
  return list
})
const page = ref(0)
const limit = 14 * 8
const total = computed(() => Math.ceil(cells.value.length / limit))
const visible = computed(() => cells.value.slice(page.value * limit, (page.value + 1) * limit))
watch([words, tab], () => {
  page.value = 0
  hover.value = 0
})
// 实录配方窗位于制造台下方，分拣器和物流站的物品选取分别靠近自己的窗口。
const anchor = computed(() => {
  const node = ui.panel === 'entity' ? chosen.value : undefined
  // 55.31、86.96、102.2、133.6 秒。相对父窗口定位，拖动后仍跟随，清单另有自己的位置。
  const pane = ui.entityWindow
  let x = ui.width * 0.32,
    y = Math.min(250, ui.height * 0.28)
  if (selected.fromPack) {
    x = ui.packWindow.x + 20
    y = ui.packWindow.y + 35
  } else if (formula) {
    x = (node && selected.grid ? pane.x : ui.width * 0.08) + 20
    if (node && selected.grid) y = pane.y + 92.5
  } else if (!compact && isArm(node)) {
    x = pane.x - 126
    y = pane.y - 105
  } else if (!compact && isStation(node)) {
    x = pane.x - 11
    y = pane.y - 10
  }
  return {x: clamp(x, 15, ui.width - size - 20), y}
})
function switchTab(number: 1 | 2) {
  tab.value = number
  words.value = ''
}
</script>

<template>
  <!-- ~ 物品或配方弹板 -->
  <!-- * 交互：左键选择，右键或 Esc 仅关闭这一层，悬停核对输入输出 -->
  <div class="bp-picker-shield" @pointerdown.self="cancel" @contextmenu.prevent.self="cancel">
    <PanelFrame
      flat
      readable
      :title="selected.title"
      :width="size"
      :x="anchor.x"
      :y="anchor.y"
      :height="compact ? (ids.length > 8 ? 202 : 156) : 392"
    >
      <div class="picker-head" :class="{compact, active: words || page > 0}">
        <template v-if="!compact">
          <button class="tab" :class="{on: tab === 1}" @click="switchTab(1)">
            <svg width="25" height="23" viewBox="0 0 32 29" fill="currentColor" aria-hidden="true">
              <g v-for="(pose, i) in ['translate(10 19)', 'translate(23 9) scale(.79)']" :key="i" :transform="pose">
                <rect
                  v-for="n in 8"
                  :key="n"
                  x="-1.9"
                  y="-10"
                  width="3.8"
                  height="4.4"
                  rx=".55"
                  :transform="'rotate(' + n * 45 + ')'"
                />
                <path
                  fill-rule="evenodd"
                  d="M-7.9 0a7.9 7.9 0 1 1 15.8 0a7.9 7.9 0 1 1-15.8 0M-3.1 0a3.1 3.1 0 1 0 6.2 0a3.1 3.1 0 1 0-6.2 0"
                />
              </g>
            </svg>
            物品
          </button>
          <button class="tab" :class="{on: tab === 2}" @click="switchTab(2)">
            <svg width="24" height="23" viewBox="0 0 32 32" fill="currentColor" aria-hidden="true">
              <path
                fill-rule="evenodd"
                d="M1 30v-3h2V12l8 4v-5l7 4V6h4v9h2V4h4v23h2v3zM7 19v5h2v-5zm6 0v5h2v-5zM17 1h6v2h-6z"
              />
            </svg>
            建筑
          </button>
        </template>
        <div class="bp-right"></div>
        <div v-if="total > 1" class="pages">
          <button :disabled="page === 0" aria-label="上一页" @click="page--"><ChevronLeft :size="14" /></button>
          {{ page + 1 }} / {{ total }}
          <button :disabled="page === total - 1" aria-label="下一页" @click="page++">
            <ChevronRight :size="14" />
          </button>
        </div>
        <div class="picker-actions" :class="{searching: words || compact}">
          <Search :size="14" class="bp-dim" />
          <input
            v-model="words"
            placeholder="名称或编号"
            aria-label="搜索物品或配方"
            @keydown.enter="cells.filter(Boolean).length === 1 && choose(cells.find(Boolean)!)"
          />
          <button v-if="selected.clear" class="bp-button" @click="choose(0)">清除</button>
        </div>
      </div>
      <div class="picker-grid" :class="{compact: size < 500}" @mouseleave="hover = 0">
        <template v-for="(id, i) in visible" :key="i">
          <button
            v-if="id"
            :class="{on: selected.value === id}"
            :aria-label="name(id)"
            :data-choice="id"
            :data-bp-item="icon(id)"
            :data-bp-recipe="formula ? id : undefined"
            @click="choose(id)"
            @mouseenter="hover = id"
            @focus="hover = id"
          >
            <ItemIcon :id="icon(id)" :recipe="formula ? id : undefined" :size="compact ? 37 : 31" />
          </button>
          <i v-else></i>
        </template>
      </div>
      <div v-if="cells.every((n) => !n)" class="empty">没有适用的{{ formula ? '配方' : '物品' }}</div>
      <div v-if="compact && cells.length" class="picker-foot">
        <template v-if="focus">
          <ItemIcon :id="icon(focus)" :size="18" />
          <strong>{{ name(focus) }}</strong>
          <span class="bp-dim">#{{ focus }}</span>
        </template>
        <span v-else class="bp-dim">悬停核对详情，单击选定{{ formula ? '配方' : '物品' }}</span>
        <span class="bp-right bp-dim">右键 / Esc 取消</span>
      </div>
    </PanelFrame>
  </div>
</template>

<style scoped lang="scss">
.bp-picker-shield {
  position: absolute;
  inset: 0;
  pointer-events: auto;
  z-index: 78;
}
.picker-head {
  &:not(.compact):not(.active):not(:hover):not(:focus-within) {
    .pages,
    .picker-actions {
      opacity: 0;
    }
  }
  height: 61px;
  display: flex;
  align-items: flex-start;
  gap: 7px;
  padding-top: 3px;
  &.compact {
    height: 35px;
    align-items: center;
    padding: 0 0 5px;
  }
  .tab {
    width: 46px;
    height: 47px;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    row-gap: 2px;
    font-size: 10px;
    font-weight: 600;
    color: #f1f7f9;
    clip-path: polygon(6px 0, 100% 0, 100% 100%, 0 100%, 0 6px);
    &:hover {
      background: rgb(169 222 240 / 0.13);
    }
    &.on {
      color: white;
      background: linear-gradient(180deg, rgb(99 126 144 / 0.32), rgb(60 93 112 / 0.28));
      box-shadow: inset 1px 1px 0 rgb(186 232 241 / 0.14);
    }
  }
  .bp-dim {
    margin-top: 7px;
  }
  input {
    width: 128px;
    height: 25px;
    min-width: 40px;
    font-size: 11px;
    background: rgb(0 4 9 / 0.34);
    border-color: rgb(176 214 236 / 0.13);
  }
  &.compact .bp-dim {
    margin: 0;
  }
  &:not(.compact) {
    padding-top: 3px;
  }
  .pages {
    display: flex;
    align-items: center;
    gap: 3px;
    height: 25px;
    font: 600 11px/20px var(--ds-font-display);
  }
  .pages button {
    display: grid;
    place-items: center;
    width: 18px;
    height: 19px;
    &:disabled {
      opacity: 0.34;
    }
    &:hover:not(:disabled) {
      background: rgb(122 196 230 / 0.3);
    }
  }
}
.picker-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  opacity: 0.34;
  &:not(.searching):not(:hover):not(:focus-within) {
    input,
    .bp-button {
      background: none !important;
      border-color: transparent !important;
      box-shadow: none !important;
    }
  }
  &:hover,
  &:focus-within,
  &.searching {
    opacity: 1;
  }
}
.picker-grid {
  display: grid;
  grid-template-columns: repeat(14, minmax(0, 1fr));
  grid-auto-rows: 33px;
  padding: 4px;
  gap: 1.5px;
  min-height: 278px;
  align-content: start;
  background: rgb(0 4 8 / 0.52);
  box-shadow:
    0 0 0 1px rgb(156 183 197 / 0.1),
    inset 0 2px 8px rgb(0 0 0 / 0.48);
  i,
  button {
    position: relative;
    display: grid;
    place-items: center;
    min-height: 0;
    min-width: 0;
    background: rgb(91 122 134 / 0.22);
  }
  button.on {
    background: rgb(129 181 200 / 0.32);
    box-shadow: inset 0 0 0 1px #bddfed;
  }
  button:hover,
  button:focus-visible {
    background: rgb(109 175 193 / 0.36);
    &:after {
      content: '';
      position: absolute;
      inset: 0;
      border: 2px solid #e6fcff;
      border-radius: 3px;
      filter: drop-shadow(0 0 2px #6cdafd);
      mask:
        linear-gradient(90deg, #000 32%, transparent 32% 68%, #000 68%),
        linear-gradient(0deg, #000 32%, transparent 32% 68%, #000 68%);
      mask-composite: intersect;
    }
    outline: none;
  }
  &.compact {
    min-height: 0;
    grid-template-columns: repeat(8, minmax(0, 1fr));
    grid-auto-rows: 43px;
  }
}
.picker-foot {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 5px;
  font-size: 11px;
  strong {
    color: var(--bp-gold);
  }
}
.empty {
  position: absolute;
  top: 53%;
  text-align: center;
  width: 100%;
  font-size: 13px;
  color: #cddce8;
}
</style>
