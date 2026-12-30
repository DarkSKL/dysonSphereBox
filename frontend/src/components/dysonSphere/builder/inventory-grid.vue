<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {ChevronLeft, ChevronRight, Star} from '@lucide/vue'
import {byMachine, info, isStation, make, modelIds} from '../../../packages/blueprint-builder/catalog'
import {
  inventoryCatalog,
  inventoryPages,
  inventorySize,
  stackCounts,
  stackCapacity,
} from '../../../packages/blueprint-builder/inventory'
import {acceptsFuel, fuelType, fuels} from '../../../packages/blueprint-builder/generation'
import {configured, fmt, manufacturing, speedMode} from '../../../packages/blueprint-builder/production'
import {station} from '../../../packages/blueprint-builder/logistics'
import {point} from '../../../packages/blueprint-builder/planet'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import ItemIcon from './item-icon.vue'

// =============== 当前工程物品清单 ===============
// 左侧三列展示常用物品，主清单按偏好显示试算余量或图内数量，流量在说明中单列。空白格不占用键盘焦点。
const {
  work,
  options,
  plan,
  ledger,
  chosen,
  command,
  edit,
  open,
  favorites,
  pin,
  message,
  picker,
  update,
  changeStation,
} = useBuilder()
const props = defineProps<{extra?: boolean; onlyUsed?: boolean; sorted?: boolean}>()
const quickVisible = defineModel<boolean>('quickVisible', {default: true})
function slotPicker(i: number) {
  const id = favorites.value[i] ?? 0
  picker.value = {
    title: '物品选取',
    mode: 'material',
    fromPack: true,
    clear: !!id,
    value: id,
    choose: (next) => pin(next, i),
  }
}
const hover = ref(0)
const quick = computed(() => Array.from({length: 36}, (_, i) => favorites.value[i] || 0))
const catalog = inventoryCatalog()
const page = ref(0)
const usedOnly = computed(() => !!props.onlyUsed)
const stock = computed(() => options.stock && !usedOnly.value)
const amount = (n: number) => (n >= 1e6 ? fmt(n / 1e6, 1) + 'M' : n >= 1e4 ? fmt(n / 1e3, 1) + 'k' : String(n))
const pages = computed(() => {
  const used = new Set([...work.value.counts.keys(), ...ledger.value.balance.keys()])
  const n = chosen.value
  if (n && isStation(n)) for (const cargo of station(n).storage) if (cargo) used.add(cargo.itemId)
  if (n && fuelType(n.item)) {
    if (n.plan?.fuel) used.add(n.plan.fuel)
    if (!usedOnly.value) for (const id of fuels(n.item)) used.add(id)
  }
  return inventoryPages(catalog, used, usedOnly.value, stock.value)
})
watch(
  () => pages.value.length,
  (n) => {
    page.value = Math.min(n - 1, page.value)
  },
)
watch([usedOnly, stock, () => props.sorted], () => {
  page.value = 0
  hover.value = 0
})
const entries = computed(() => {
  const ids = pages.value[page.value] ?? []
  const counts = work.value.counts
  let stacks: (number | undefined)[] | undefined
  if (stock.value && !page.value) {
    // 燃料槽按一组装填，切换或取下时自动退还。不把每分钟流量当成已消耗库存。
    const booked = new Map(counts)
    for (const plant of work.value.powerNodes.values()) {
      const fuel = plant.plan?.fuel
      if (fuel && acceptsFuel(plant.item, fuel)) booked.set(fuel, (booked.get(fuel) ?? 0) + stackCapacity(fuel))
    }
    stacks = stackCounts(ids, booked)
  }
  const cells = Array.from({length: inventorySize}, (_, i) => {
    const id = ids[i]
    if (!id) return null
    const flow = !modelIds[id]
    const n = stacks?.[i]
    if (flow && n === 0) return null
    const actual = counts.get(id)
    return {id, flow, count: n != null ? String(n) : actual ? amount(actual) : ''}
  })
  // 整理只改变查看顺序，快捷栏的固定位置、原来的多组余量和未整理时的空格保持不变。
  if (props.sorted)
    cells.sort((a, b) => {
      if (!a || !b) return Number(!a) - Number(!b)
      return (catalog.order.get(a.id) ?? 0) - (catalog.order.get(b.id) ?? 0)
    })
  return cells
})
function turn(step: number) {
  hover.value = 0
  page.value = Math.max(0, Math.min(pages.value.length - 1, page.value + step))
}
const caption = computed(() => {
  if (!hover.value && chosen.value && fuelType(chosen.value.item))
    return '点击' + fuelType(chosen.value.item) + '燃料装入发电设施，右键燃料槽取下'
  if (!hover.value)
    return isStation(chosen.value)
      ? '点击物品填入空栏位，右键固定到快捷栏'
      : '左键拿取建筑或查看材料信息，右键固定到快捷栏'
  const id = hover.value,
    r = ledger.value.balance.get(id)
  const value = r
    ? '消耗 ' + fmt(r.input) + '　产出 ' + fmt(r.output) + ' / 分钟'
    : modelIds[id]
      ? '图纸内 ' + (work.value.counts.get(id) || 0) + ' 个'
      : '图中暂无生产和消耗'
  return info(id).name + '　' + value
})
function hint(id: number, flow: boolean) {
  const n = chosen.value
  if (n && acceptsFuel(n.item, id)) return '左键装入燃料　右键固定 / 取消'
  if (n && isStation(n)) return '左键填入空栏位　右键固定 / 取消'
  if (n && manufacturing(n.item) && flow && byMachine.get(n.item)?.some((r) => r.outputs[0]?.id === id))
    return '左键设为制造配方　右键固定 / 取消'
  if (flow && !ledger.value.balance.has(id)) return '左键查看制造方式　右键固定 / 取消'
  return (flow ? '左键查看产能' : '左键拿取建筑') + '　右键固定 / 取消'
}
function pick(id: number, flow: boolean) {
  const n = chosen.value
  if (n && acceptsFuel(n.item, id)) {
    plan(n, {fuel: id, power: undefined})
    return
  }
  if (n && isStation(n)) {
    const slots = station(n).storage
    if (slots.some((s) => s?.itemId === id)) {
      message('该物品已在物流站中', true)
      return
    }
    const slot = slots.findIndex((s) => !s)
    if (slot < 0) {
      message('没有空栏位，请点击要更换的货物', true)
      return
    }
    changeStation(n.id, {storage: [{slot, itemId: id}]}, '从物品清单设置货物')
    return
  }
  if (flow) {
    if (n && manufacturing(n.item)) {
      const formulas = byMachine.get(n.item)?.filter((r) => r.outputs[0]?.id === id) ?? []
      const apply = (recipe: number) =>
        update(n, configured(n, recipe, n.plan?.spray, !!n.recipe && speedMode(n)), '从物品清单选择配方')
      if (formulas.length === 1) return apply(formulas[0].id)
      if (formulas.length > 1) {
        picker.value = {title: '选择制造方式', mode: 'recipe', items: formulas.map((r) => r.id), choose: apply}
        return
      }
    }
    if (ledger.value.balance.has(id)) command('stats')
    else {
      const sources = [...byMachine].filter(([, recipes]) => recipes.some((r) => r.outputs.some((o) => o.id === id)))
      if (!sources.length) {
        message(info(id).name + ' 可从外部输入，右键固定到快捷栏')
        return
      }
      picker.value = {
        title: '选择制造设施',
        mode: 'material',
        items: sources.map(([item]) => item),
        choose: (item) => {
          const r = byMachine.get(item)!.find((r) => r.outputs.some((o) => o.id === id))!
          open('none')
          edit.value?.part(item, configured(make(item, point(0)), r.id))
        },
      }
    }
    return
  }
  open('none')
  edit.value?.part(id)
}
</script>

<template>
  <!-- ~ 物料和建筑格 -->
  <!-- * 交互：左键拿取或查看产能，右键固定与解除。本机常用栏不会写到游戏蓝图 -->
  <div v-if="props.extra" class="inventory-top">
    <label title="显示左侧物流物品栏，鼠标中键可设置物品">
      <input type="checkbox" v-model="quickVisible" aria-label="物流物品栏" />
      物流
    </label>
    <span v-if="usedOnly" class="used">仅看已用</span>
  </div>
  <div class="pager" v-if="!usedOnly || pages.length > 1">
    <button
      v-if="!usedOnly"
      class="stock-toggle"
      role="switch"
      :aria-checked="stock"
      aria-label="按实录备料试算"
      :title="
        stock
          ? '正在按实录堆数和图鉴容量估算余量，点击切换到已放置数量'
          : '正在显示图内已放置数，点击切换到实录备料余量'
      "
      @click="options.stock = !stock"
    >
      {{ stock ? '试算余量' : '已放置' }}
    </button>
    <template v-if="pages.length > 1">
      <button aria-label="上一页物品" :disabled="!page" @click="turn(-1)"><ChevronLeft :size="14" /></button>
      <span>{{ page + 1 }} / {{ pages.length }}</span>
      <button aria-label="下一页物品" :disabled="page === pages.length - 1" @click="turn(1)">
        <ChevronRight :size="14" />
      </button>
    </template>
  </div>
  <div class="inventory-grid" @mouseleave="hover = 0">
    <div v-if="props.extra && quickVisible" class="pinned" aria-label="物流快捷物品">
      <template v-for="(id, i) in quick" :key="i">
        <button
          v-if="id"
          :data-bp-item="id"
          data-bp-hint="中键更换物品　右键解除固定"
          @mousedown.middle.stop.prevent="slotPicker(i)"
          @mouseenter="hover = id"
          :aria-label="'快捷 ' + info(id).name"
          @click="pick(id, !modelIds[id])"
          @contextmenu.stop.prevent="pin(id)"
        >
          <ItemIcon :id="id" :size="32" />
        </button>
        <button
          v-else
          class="free"
          :aria-label="'设置物流物品 ' + (i + 1)"
          @mouseenter="hover = 0"
          @click="slotPicker(i)"
          @mousedown.middle.stop.prevent="slotPicker(i)"
          title="选择物品"
        ></button>
      </template>
    </div>
    <div class="backpack" :aria-label="'物品清单 第' + (page + 1) + '页'">
      <template v-for="(cell, i) in entries" :key="i">
        <button
          v-if="cell"
          :data-bp-item="cell.id"
          :data-bp-hint="hint(cell.id, cell.flow)"
          :aria-label="info(cell.id).name"
          :class="{made: cell.count, exhausted: cell.count === '0'}"
          @click="pick(cell.id, cell.flow)"
          @contextmenu.stop.prevent="pin(cell.id)"
          @mouseenter="hover = cell.id"
          @focus="hover = cell.id"
        >
          <ItemIcon :id="cell.id" :size="33" />
          <Star v-if="favorites.includes(cell.id)" :size="10" fill="#ffd968" class="favorite" />
          <span v-if="cell.count" class="count">{{ cell.count }}</span>
        </button>
        <i v-else @mouseenter="hover = 0"></i>
      </template>
    </div>
  </div>
  <div class="caption" v-if="props.extra">
    {{ caption }}
    <span>
      {{ quickVisible ? '中键设置物流栏物品。' : ''
      }}{{ stock ? '按实录组数和图鉴容量试算，备料用完仍可建造。' : '角标为图内建筑数量，悬停查看每分钟用量。' }}
    </span>
  </div>
</template>

<style scoped lang="scss">
.inventory-top {
  display: flex;
  align-items: center;
  height: 15px;
  margin-bottom: 3px;
  gap: 12px;
  .used {
    color: #bdf4fb;
  }
  padding-left: 2px;
  font-size: 11px;
  label {
    display: flex;
    align-items: center;
    gap: 4px;
    cursor: pointer;
  }
  input {
    accent-color: #beedff;
    width: 12px;
    height: 12px;
    margin: 0;
  }
}
.pager {
  position: absolute;
  right: 0;
  top: -22px;
  display: flex;
  align-items: center;
  font: 600 11px/19px var(--ds-font-display);
  color: #d3e7f1;
  span {
    min-width: 29px;
    text-align: center;
  }
  button {
    display: grid;
    place-items: center;
    width: 19px;
    height: 19px;
  }
  .stock-toggle {
    flex-shrink: 0;
    width: 50px;
    margin-right: 3px;
    color: #a7c6d2;
    font: 550 10px/19px var(--ds-font-ui);
    &[aria-checked='true'] {
      color: #aff9fd;
    }
  }
  button:disabled {
    opacity: 0.36;
  }
  button:not(:disabled):hover {
    background: rgb(86 187 221 / 0.38);
    color: white;
  }
}
.inventory-top + .pager {
  top: 0;
}
// 建筑窗口待机时只留物品网格。鼠标移入或键盘聚焦后再显示扩展的分页键。
@media (hover: hover) {
  :global(.builder-viewport .bp-window:not(:hover):not(:has(:focus-visible)) .pager) {
    opacity: 0;
  }
}
.inventory-top ~ .inventory-grid {
  height: 451px;
}
.caption {
  color: #eff2f6;
  text-align: center;
  font-size: 10.5px;
  line-height: 13px;
  margin-top: 2px;
  span {
    display: block;
    color: #c7d5df;
  }
}
.inventory-grid {
  display: flex;
  gap: 6px;
  align-items: stretch;
  width: 100%;
  height: 452px;
}
.pinned,
.backpack {
  background: rgb(0 6 11 / 0.47);
  box-shadow: inset 0 1px 5px rgb(0 0 0 / 0.42);
  display: grid;
  grid-template-rows: repeat(12, minmax(0, 1fr));
  gap: 1.5px;
  padding: 1px;
  button,
  i {
    width: 100%;
    height: 100%;
    position: relative;
    min-width: 0;
    min-height: 0;
    display: grid;
    place-items: center;
  }
  button {
    background: linear-gradient(155deg, rgb(106 149 165 / 0.29), rgb(58 87 102 / 0.35));
    clip-path: polygon(4px 0, 100% 0, 100% 100%, 0 100%, 0 4px);
  }
  button.made {
    background: rgb(91 155 180 / 0.35);
  }
  button:hover,
  button:focus-visible {
    background: rgb(108 187 215 / 0.5);
    box-shadow: inset 0 0 0 1.6px #cefaff;
  }
  .favorite {
    position: absolute;
    top: 2px;
    left: 2px;
    stroke: #5a3c16;
  }
  .exhausted .count {
    color: #ff987d;
  }
  .count {
    position: absolute;
    transform: scaleX(0.87);
    transform-origin: right bottom;
    right: 1px;
    bottom: 0;
    color: #aafaff;
    font: 700 10px/12px var(--ds-font-display);
    text-shadow:
      0 1px 2px #010712,
      1px 0 2px #000,
      -1px -1px 2px #001c26,
      0 0 4px #00a8e8;
  }
}
.pinned {
  grid-template-columns: repeat(3, minmax(0, 1fr));
  width: 113px;
  button.free {
    background: rgb(103 148 166 / 0.2);
    clip-path: none;
    &:hover {
      background: rgb(100 182 223 / 0.37);
    }
  }
}
.backpack {
  flex: 1;
  max-width: 454px;
  box-shadow:
    inset 0 0 0 1px rgb(122 173 199 / 0.22),
    0 0 0 3px rgb(0 10 19 / 0.22);
  grid-template-columns: repeat(12, minmax(0, 1fr));
}
</style>
