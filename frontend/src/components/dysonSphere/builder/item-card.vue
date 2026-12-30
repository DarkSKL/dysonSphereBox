<script setup lang="ts">
import {computed, nextTick, ref, shallowRef, watch} from 'vue'
import {ChevronLeft} from '@lucide/vue'
import {
  distinctFormula,
  info,
  itemDetails,
  productionRecipe,
  recipeDetails,
  recipes,
} from '../../../packages/blueprint-builder/catalog'
import {clamp} from '../../../packages/blueprint-builder/planet'
import {capacity, configured, extraAllowed, fmt, manufacturing} from '../../../packages/blueprint-builder/production'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {itemSpecs, facilityLabel} from '../../../packages/blueprint-builder/item-spec'
import ItemIcon from './item-icon.vue'

// =============== 建造栏、背包与配方共用的物品说明 ===============
// 工作区统一监听事件。只有指针停留在同一个按钮上才查询配方和测量卡片，移动相机时不参与任何计算。
const {ui, viewport, hud, chosen, picker} = useBuilder()
const card = ref<HTMLElement>()
const target = shallowRef<{id: number; recipe: number; hint?: string; dock: boolean}>()
const style = shallowRef<{left: string; top: string; visibility: 'hidden' | 'visible'}>()
const id = computed(() => target.value?.id || 0)
const item = computed(() => info(id.value))
const entry = computed(() => itemDetails.get(id.value))
const recipe = computed(() => (target.value?.recipe ? recipes.get(target.value.recipe) : productionRecipe(id.value)))
const formula = computed(() => recipeDetails.get(recipe.value?.id ?? 0))
const special = computed(() => (target.value?.recipe ? distinctFormula(target.value.recipe) : undefined))
const title = computed(() =>
  special.value
    ? '(公式) ' + special.value.name.zh
    : target.value?.recipe
      ? recipe.value?.name || item.value.name
      : item.value.name,
)
const specs = computed(() => itemSpecs(id.value, recipe.value))
const intro = computed(
  () => special.value?.description || entry.value?.description || formula.value?.description || item.value.name,
)
const narrow = computed(() => !!special.value || (!specs.value.hp && !specs.value.rows.length))
const wide = computed(
  () =>
    (!special.value && intro.value.length > 98) ||
    specs.value.rows.some((p) => p.label.length + p.value.length > 19) ||
    specs.value.rows.length > 6,
)
const medium = computed(() => [2011, 2012, 2013, 2014, 2317].includes(id.value))
const facility = computed(() => {
  const r = recipe.value
  if (!r) return ''
  const machine = chosen.value && r.machines.includes(chosen.value.item) ? chosen.value.item : r.machines[0]
  return facilityLabel(machine)
})
const rate = computed(() => {
  const n = chosen.value,
    r = recipe.value
  if (!n || !r || !target.value?.recipe || !manufacturing(n.item) || !r.machines.includes(n.item)) return
  return capacity(configured(n, r.id, n.plan?.spray, n.plan?.acceleration)).full
})
let current: HTMLElement | undefined,
  timer = 0
function hide() {
  window.clearTimeout(timer)
  current = undefined
  target.value = undefined
}
function enter(event: Event) {
  if (!(event.target instanceof Element)) return
  const button = event.target.closest<HTMLElement>('[data-bp-item]')
  if (!button || button === current) return
  const code = Number(button.dataset.bpItem)
  if (!code) return
  hide()
  current = button
  const pointer = event instanceof PointerEvent ? event : null
  timer = window.setTimeout(
    async () => {
      if (button !== current || !button.isConnected || !viewport.value) return
      const root = viewport.value.getBoundingClientRect(),
        rect = button.getBoundingClientRect()
      const x = ((pointer?.clientX ?? rect.right) - root.left) / ui.scale
      const y = ((pointer?.clientY ?? rect.top) - root.top) / ui.scale
      style.value = {left: '0', top: '0', visibility: 'hidden'}
      target.value = {
        id: code,
        recipe: Number(button.dataset.bpRecipe) || 0,
        hint: button.dataset.bpHint,
        dock: button.matches('.bp-dock .part'),
      }
      await nextTick()
      if (button !== current || !card.value) return
      const width = card.value.offsetWidth,
        height = card.value.offsetHeight
      const dock = target.value?.dock
      // 57.55、106.1 和 107.3 秒。配方说明总在按钮左端内缩约 10 像素、下方约 5 像素。
      // 同一格从不同方向进入时固定位置，靠边才翻转，避免遮住当前格。
      const fixed = !!target.value?.recipe && !!button.closest('.picker-grid')
      const origin = (rect.left - root.left) / ui.scale
      const right = fixed ? origin + 10 : x + 14
      const below = fixed ? (rect.bottom - root.top) / ui.scale + 5 : y + 18
      const left = dock
        ? ((rect.left + rect.right) / 2 - root.left) / ui.scale - width / 2
        : right + width + 8 > ui.width
          ? (fixed ? origin : x) - width - 14
          : right
      const top = dock
        ? (rect.top - root.top) / ui.scale - height - 3
        : below + height + 8 > ui.height
          ? (rect.top - root.top) / ui.scale - height - 9
          : below
      style.value = {
        left: clamp(left, 8, ui.width - width - 8) + 'px',
        top: clamp(top, 8, ui.height - height - 8) + 'px',
        visibility: 'visible',
      }
    },
    button.dataset.bpRecipe ? 100 : 220,
  )
}
function leave(event: PointerEvent) {
  if (!current || (event.relatedTarget instanceof Node && current.contains(event.relatedTarget))) return
  hide()
}
watch([() => ui.panel, () => ui.width, () => ui.height, () => ui.active, () => hud.group, picker], hide)
watch(
  viewport,
  (root, _, cleanup) => {
    if (!root) return
    const events = new AbortController()
    const options = {capture: true, passive: true, signal: events.signal}
    root.addEventListener('pointerover', enter, options)
    root.addEventListener('pointerout', leave, options)
    root.addEventListener(
      'focusin',
      (e) => {
        if (e.target instanceof HTMLElement && e.target.matches(':focus-visible')) enter(e)
      },
      options,
    )
    // 建造快捷键可在画布未获焦时触发，按 F 键换件也要收起旧说明。
    window.addEventListener('keydown', hide, options)
    for (const type of ['pointerdown', 'focusout', 'scroll', 'wheel']) root.addEventListener(type, hide, options)
    cleanup(() => {
      hide()
      events.abort()
    })
  },
  {immediate: true},
)
</script>

<template>
  <!-- ~ 游戏内物品信息卡 -->
  <!-- * 说明：显示设备参数、手动制作资格、配方用量与当前机型满载产能。耐久加成仅为实录的预览值 -->
  <!-- * 边界：鼠标穿透，不挡住原按钮或配方选择，靠近视口边缘时自动向上或向左翻转 -->
  <aside
    v-if="target"
    ref="card"
    class="bp-item-card"
    :class="{wide, medium, narrow, explosive: specs.after.length > 0 && !special}"
    :style="style"
    role="tooltip"
    :aria-description="rate ? '当前机型满载 ' + fmt(rate, 2) + ' / 分钟' : undefined"
  >
    <h3>{{ title }}</h3>
    <div class="group">{{ special ? facility : specs.group }}</div>
    <p v-if="!narrow" class="intro">{{ intro }}</p>
    <div class="specs">
      <ItemIcon :id="id" :recipe="target.recipe" :size="60" />
      <div class="fields">
        <p v-if="narrow" class="intro">{{ intro }}</p>
        <template v-if="!special">
          <div v-if="specs.hp" class="pair" aria-description="按实录预览结构强化加成 20%">
            <span>耐久度</span>
            <b>
              {{ specs.hp }}
              <i>+ {{ specs.bonus }}</i>
              hp
            </b>
          </div>
          <div v-for="f in specs.rows" :key="f.label" class="pair">
            <span>{{ f.label }}</span>
            <b :class="{dim: f.disabled}">{{ f.value }}</b>
          </div>
          <div v-if="facility" class="pair">
            <span>制造于</span>
            <b>{{ facility }}</b>
          </div>
          <div v-if="specs.manual" class="pair">
            <span>手动制造</span>
            <b>合成面板</b>
          </div>
          <div
            v-for="f in specs.after"
            :key="f.label"
            class="pair"
            :aria-description="f.bonus ? '实录中科技提升的示例，不计入蓝图' : undefined"
          >
            <span>{{ f.label }}</span>
            <b>
              {{ f.value }}
              <template v-if="f.bonus">
                <i>+ {{ f.bonus.toFixed(1) }}</i>
                hp
              </template>
            </b>
          </div>
        </template>
      </div>
    </div>
    <template v-if="recipe">
      <div v-if="target.recipe && recipe.spray && recipe.inputs.length" class="spray">
        + 该配方的原料若都涂有增产剂，则可以获得
        <template v-if="extraAllowed(recipe)">
          <b class="extra">额外产出</b>
          或
        </template>
        <em>加速生产</em>
        的效果
      </div>
      <div class="recipe">
        <div v-for="p in recipe.outputs" :key="'o' + p.id">
          <ItemIcon :id="p.id" :size="27" />
          <span>{{ fmt(p.n) }}</span>
        </div>
        <div class="duration">
          <b>{{ fmt(recipe.seconds) }} s</b>
          <ChevronLeft :size="12" fill="currentColor" />
        </div>
        <div v-for="p in recipe.inputs" :key="'i' + p.id">
          <ItemIcon :id="p.id" :size="26" />
          <span>{{ fmt(p.n) }}</span>
        </div>
      </div>
    </template>
    <div v-if="target.hint" class="hint">{{ target.hint }}</div>
  </aside>
</template>

<style scoped lang="scss">
.bp-item-card {
  position: absolute;
  pointer-events: none;
  z-index: 118;
  width: min(217px, 100% - 16px);
  &.medium {
    width: min(235px, 100% - 16px);
  }
  &.wide {
    width: min(267px, 100% - 16px);
  }
  &.explosive {
    width: min(257px, 100% - 16px);
    .intro {
      font-size: 10px;
      line-height: 1.31;
    }
  }
  &.narrow .intro {
    margin: 0 0 6px;
  }
  &.narrow .specs {
    align-items: flex-start;
  }
  padding: 5px 8px 5px;
  max-height: calc(100% - 16px);
  overflow: hidden;
  border: 1px solid #95afbd54;
  border-radius: 3px;
  box-shadow: 0 3px 8px #0007;
  background: linear-gradient(120deg, rgba(5, 12, 19, 0.96), rgba(6, 19, 27, 0.94));
  color: #fff;
  font: 550 10.5px/1.25 var(--ds-font-ui);
  text-shadow: 0 1px 2px #000b;
  h3 {
    margin: 0 0 1px;
    color: #ffd58b;
    font-size: 12.5px;
    line-height: 1.17;
    font-weight: 700;
    text-shadow: 0 0 6px #ff9c4da3;
  }
  .group {
    color: #e0dfdf;
    margin-bottom: 1.5px;
  }
  .intro {
    margin: 0;
    text-indent: 1.8em;
    line-height: 1.25;
    overflow-wrap: anywhere;
  }
  .specs {
    display: flex;
    gap: 9px;
    align-items: flex-start;
    margin: 6px 0 7px;
  }
  .fields {
    flex: 1;
    min-width: 0;
    padding-left: 0;
  }
  .pair {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 2px;
    color: #cacdd2;
    line-height: 1.22;
    span {
      flex-shrink: 0;
    }
    i {
      font-style: normal;
      color: #a6f7ff;
      text-shadow: 0 0 4px #36d9ff70;
    }
    .dim {
      color: #98a4aaa3;
    }
    b {
      text-align: right;
      color: white;
      font: 650 10px/1.18 var(--ds-font-display);
    }
  }
  .spray,
  .recipe,
  .hint {
    border-top: 1px solid #8699a83a;
  }
  .spray {
    padding: 8px 0 7px;
  }
  .extra {
    color: #8bffff;
    text-shadow: 0 0 5px #00d7ff8c;
  }
  em {
    color: #ffca8c;
    font-style: normal;
    text-shadow: 0 0 5px #ff9a4c77;
  }
  .recipe {
    display: flex;
    gap: 1px;
    flex-wrap: wrap;
    padding: 6px 1px 1px;
    align-items: center;
    & > div {
      position: relative;
      width: 28px;
      height: 28px;
    }
    & > div > span:last-child {
      position: absolute;
      bottom: -1px;
      right: 0;
      color: #baf7ff;
      text-shadow:
        0 1px 2px #001,
        0 0 4px #00eaff;
      font: 600 10px var(--ds-font-display);
    }
    .duration {
      width: 30px;
      display: grid;
      place-items: center;
      align-content: center;
      font: 500 9px/1.1 var(--ds-font-display);
      color: #ffcf90;
      &:after {
        content: '';
        width: 19px;
        height: 1px;
        background: #fff;
        position: absolute;
        top: 64%;
        left: 6px;
      }
      svg {
        margin-right: auto;
        align-self: center;
        color: white;
      }
    }
  }
  .hint {
    margin-top: 5px;
    padding-top: 5px;
    color: #ffdb90;
  }
}
</style>
