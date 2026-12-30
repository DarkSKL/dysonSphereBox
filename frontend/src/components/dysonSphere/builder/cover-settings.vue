<script setup lang="ts">
import {computed} from 'vue'
import {Plus} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {info, knownItem} from '../../../packages/blueprint-builder/catalog'
import {changeMetadata, coverLayouts, coverOf} from '../../../packages/blueprint-builder/cover'
import ItemIcon from './item-icon.vue'
import CoverIcon from './cover-icon.vue'

// =============== 蓝图封面设置 ===============
// 只写显式改动。保留导入图纸的原始信封，清空封面和恢复原图是两个独立操作。
defineProps<{compact?: boolean}>()
const {work, picker, ledger} = useBuilder()
const current = computed(() => coverOf(work.value))
const icons = computed(() => current.value.icons.filter(Boolean))
const layouts = computed(() => coverLayouts(icons.value.length))
const editable = computed(() => icons.value.every(knownItem) && new Set(icons.value).size === icons.value.length)
const products = computed(() =>
  [...ledger.value.balance.values()]
    .filter((r) => r.n > 1e-6 && knownItem(r.id))
    .sort((a, b) => b.n - a.n || a.id - b.id)
    .slice(0, 5)
    .map((row) => row.id),
)
function set(ids: readonly number[], layout?: number) {
  changeMetadata(work.value, {cover: {icons: ids, layout}})
}
function replace(index: number, id: number) {
  const ids = icons.value.slice()
  if (!id) ids.splice(index, 1)
  else {
    const old = ids.indexOf(id)
    if (old === index) return
    if (old !== -1) {
      if (index === ids.length) throw Error('已选中这个图标')
      ids[old] = ids[index]
    }
    ids[index] = id
  }
  set(
    ids,
    ids.length === icons.value.length && layouts.value.includes(current.value.layout)
      ? current.value.layout
      : undefined,
  )
}
function pick(index: number) {
  const value = icons.value[index]
  const source = work.value
  const before = current.value
  picker.value = {
    title: '蓝图封面图标',
    mode: 'material',
    grid: true,
    clear: !!value,
    value,
    choose: (id) => {
      if (
        work.value !== source ||
        current.value.layout !== before.layout ||
        current.value.icons.join(',') !== before.icons.join(',')
      )
        throw Error('蓝图封面已改变，请重新选择')
      replace(index, id)
    },
  }
}
</script>
<template>
  <!-- ~ 原生图标与布局 -->
  <!-- * 点击选取，同一物品换位，右键移除。封面和文字独立进入撤销栈。 -->
  <div class="cover-settings" :class="{compact}">
    <CoverIcon :cover="current" :size="compact ? 86 : 134" />
    <div class="controls">
      <div class="bp-line">
        <strong>封面图标</strong>
        <span class="bp-dim">{{ icons.length }} / 5</span>
        <button class="bp-button bp-right" :disabled="!products.length" @click="set(products)">按净产出设置</button>
        <button class="bp-button" :disabled="!icons.length" @click="set([])">清空</button>
        <button class="bp-button" :disabled="!work.cover" @click="changeMetadata(work, {cover: null})">恢复原图</button>
      </div>
      <div class="icon-list">
        <button
          v-for="i in 5"
          :key="i"
          :disabled="!editable || i > icons.length + 1"
          :aria-label="'选择封面图标 ' + i"
          :title="icons[i - 1] ? info(icons[i - 1]).name : '添加封面图标'"
          @click="pick(i - 1)"
          @contextmenu.prevent.stop="icons[i - 1] && editable && replace(i - 1, 0)"
        >
          <ItemIcon v-if="icons[i - 1]" :id="icons[i - 1]" :size="37" />
          <Plus v-else-if="i === icons.length + 1" :size="18" />
          <span v-else>{{ i }}</span>
        </button>
      </div>
      <div class="bp-caption" v-if="editable">点击选择物品，选中已有图标可交换位置，右键移除。</div>
      <div class="bp-caption bp-gold" v-else>含特殊图标，将原样保留。清空封面后可重选物品。</div>
      <div class="layout">
        <span>图标布局</span>
        <template v-if="icons.length && editable">
          <button
            v-for="layout in layouts"
            :key="layout"
            :aria-pressed="current.layout === layout"
            :aria-label="'封面布局 ' + layout"
            @click="set(icons, layout)"
          >
            <CoverIcon :size="39" :cover="{icons, layout}" />
          </button>
        </template>
        <span v-else class="bp-dim">{{ icons.length ? '原始布局 ' + current.layout : '未设置' }}</span>
      </div>
    </div>
  </div>
</template>
<style scoped lang="scss">
.cover-settings {
  display: grid;
  grid-template-columns: 134px 1fr;
  gap: 23px;
  align-items: center;
  padding: 12px 18px;
  background: rgb(4 12 24 / 0.58);
  border: 1px solid var(--line);
  font-size: 12px;
  &.compact {
    grid-template-columns: 86px minmax(0, 1fr);
    padding: 10px;
    gap: 10px;
    .bp-line {
      gap: 5px;
    }
    .bp-button {
      padding-inline: 6px;
    }
    .layout {
      flex-wrap: wrap;
    }
  }
  .bp-line {
    margin: 0 0 10px;
  }
  .bp-button {
    font-size: 11px;
    padding: 3px 8px;
    min-height: 23px;
  }
  .icon-list,
  .layout {
    display: flex;
    gap: 5px;
    align-items: center;
    button {
      display: grid;
      place-items: center;
      color: var(--bp-dim);
      background: rgb(67 108 126 / 0.21);
      border: 1px solid rgb(139 197 223 / 0.17);
      width: 44px;
      height: 44px;
      transition:
        background-color 90ms,
        border-color 90ms;
      &:hover:enabled,
      &[aria-pressed='true'] {
        background-color: rgb(77 191 213 / 0.19);
        border-color: var(--bp-cyan);
        color: white;
      }
    }
  }
  .layout {
    min-height: 44px;
    margin-top: 8px;
    > span {
      margin-right: 8px;
    }
  }
}
</style>
