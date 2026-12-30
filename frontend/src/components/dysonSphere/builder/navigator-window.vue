<script setup lang="ts">
import {computed, onBeforeUnmount, ref, shallowRef, watchEffect} from 'vue'
import {Globe2, LocateFixed, Settings2} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {cells, clamp, coords, point, rowMeters, snap, wrap} from '../../../packages/blueprint-builder/planet'
import {eastSpacing, type Proposal} from '../../../packages/blueprint-builder/placement'
import {TransferCheck, type TransferState} from '../../../packages/blueprint-builder/relocation'
import {info, isBelt, isStation, label} from '../../../packages/blueprint-builder/catalog'
import {fmt, recipeOf} from '../../../packages/blueprint-builder/production'
import ItemIcon from './item-icon.vue'
import PanelFrame from './panel-frame.vue'

// =============== 全球经纬定位与建筑搜索 ===============
// 经纬输入使用度，支持南纬、西经负数；图中回归线直接来自当前星球的分段表。结果分批显示，避免大量 DOM。
const {hud, work, ui, edit, locate, open, tool} = useBuilder()
const search = computed(() => ui.panel === 'find')
const query = ref('')
const page = ref(60)
const lon = ref(+(hud.camera.x * 0.36).toFixed(3))
const lat = ref(+(hud.camera.y * 0.36).toFixed(3))
const align = ref(true)
const cursor = computed(() => {
  const p = point(wrap(clamp(+lon.value || 0, -180, 180) / 0.36), clamp(+lat.value || 0, -90, 90) / 0.36)
  return align.value ? snap(p) : p
})
const check = new TransferCheck()
const candidate = shallowRef<Proposal>()
const pending = ref('')
const count = ref(0)
function report(stage: TransferState) {
  candidate.value = stage.plan
  count.value = stage.stamp.nodes.length
  pending.value = stage.plan ? '' : '检查碰撞　' + stage.progress + '%'
}
watchEffect(() => {
  void ui.revision
  pending.value = ''
  if (search.value || !ui.active) {
    candidate.value = undefined
    check.cancel()
    return
  }
  candidate.value = edit.value?.coordinatePlan(cursor.value, align.value, check, report)
})
onBeforeUnmount(() => check.cancel())
const spacing = computed(() => (tool.mode === 'place' ? eastSpacing(cursor.value, tool) : undefined))
const action = computed(() =>
  tool.mode === 'move' ? '移动选区' : tool.mode === 'paste' ? '粘贴选区' : info(tool.item).name,
)
function placeHere() {
  if (edit.value?.placeAt(cursor.value, align.value, check)) open('none')
}
const markers = computed(() => {
  const size = work.value.nodes.size
  const skip = Math.max(1, Math.ceil(size / 1100))
  return [...work.value.nodes.values()].filter((n, i) => i % skip === 0 || isStation(n))
})
const rows = Array.from({length: 500}, (_, i) => i - 249.5).filter((y) => cells(y + 0.1) !== cells(y - 0.1))
const results = computed(() => {
  const q = query.value.trim().toLowerCase()
  const list = [...work.value.nodes.values()]
  if (!q) return list
  return list.filter(
    (n) =>
      '#' + n.id === q ||
      String(n.item) === q ||
      label(n).toLowerCase().includes(q) ||
      n.plan?.note?.toLowerCase().includes(q) ||
      recipeOf(n)?.name.toLowerCase().includes(q),
  )
})
function aim(x: number, y: number) {
  lon.value = +x.toFixed(2)
  lat.value = +y.toFixed(2)
}
function clicked(e: MouseEvent) {
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
  aim(((e.clientX - box.left) / box.width) * 360 - 180, 90 - ((e.clientY - box.top) / box.height) * 180)
}
function go() {
  edit.value?.goTo(cursor.value)
  open('none')
}
function globe() {
  edit.value?.globe()
  open('none')
}
</script>

<template>
  <!-- ~ 球面位置和搜索列表 -->
  <!-- * 交互：单击地图指定经纬度，双击直接定位，查找使用名称、#编号、配方或备注 -->
  <PanelFrame :title="search ? '查找建筑' : '全球导航'" :width="676" :height="candidate || pending ? 642 : 552" center>
    <div class="bp-tabs">
      <button :class="{on: !search}" @click="open('planet')">经纬定位</button>
      <button :class="{on: search}" @click="open('find')">建筑搜索</button>
      <button class="bp-right" @click="globe">
        <Globe2 :size="16" />
        全球视角 M
      </button>
    </div>
    <template v-if="!search">
      <svg class="map" viewBox="0 0 1000 500" role="img" aria-label="全球经纬度地图" @click="clicked" @dblclick="go">
        <path v-for="i in 19" :key="i" :d="'M' + i * 50 + ' 0v500'" stroke="#7fefff33" />
        <path v-for="i in 9" :key="'y' + i" :d="'M0 ' + i * 50 + 'h1000'" stroke="#7fefff36" />
        <path
          v-for="i in rows"
          :key="'s' + i"
          :d="'M0 ' + (250 - i) + 'h1000'"
          stroke="#faa451a6"
          stroke-dasharray="5 6"
        />
        <path d="M0 250h1000M500 0v500" stroke="#8beeff99" stroke-width="2" />
        <text v-for="i in 5" :key="'m' + i" x="14" :y="i * 83.333 + 6" fill="#a9d7e6" font-size="15">
          {{ 90 - i * 30 }}°
        </text>
        <g text-anchor="end" font-size="13">
          <text x="988" y="34" fill="#90cce0" opacity="0.82">寒带</text>
          <text x="988" y="138" fill="#90cce0" opacity="0.82">温带</text>
          <text x="988" y="244" fill="#ffd282" opacity="0.92">赤道 · 热带</text>
          <text x="988" y="366" fill="#90cce0" opacity="0.82">温带</text>
          <text x="988" y="474" fill="#90cce0" opacity="0.82">寒带</text>
        </g>
        <circle
          v-for="n in markers"
          :key="n.id"
          :cx="500 + n.x"
          :cy="250 - n.y"
          :r="isStation(n) ? 4 : isBelt(n) ? 1.2 : 2.4"
          :fill="isBelt(n) ? '#34deff' : '#ffde79'"
        />
        <g
          :transform="'translate(' + (500 + cursor.x) + ' ' + (250 - cursor.y) + ')'"
          stroke="#8dffca"
          stroke-width="2.4"
          fill="none"
        >
          <circle r="16" stroke="rgba(141, 255, 202, 0.32)" stroke-width="1.4" stroke-dasharray="4 4" />
          <circle r="10" />
          <path d="M-22 0h44M0 -22v44" />
        </g>
      </svg>
      <div class="bp-line">
        <label>
          经度
          <input
            v-model.number="lon"
            type="number"
            step=".36"
            min="-180"
            max="180"
            aria-label="经度"
            @keydown.enter="go"
          />
        </label>
        <label>
          纬度
          <input
            v-model.number="lat"
            type="number"
            step=".36"
            min="-90"
            max="90"
            aria-label="纬度"
            @keydown.enter="go"
          />
        </label>
        <label>
          <input v-model="align" type="checkbox" />
          吸附最近网格
        </label>
        <button class="bp-button primary bp-right" @click="go">
          <LocateFixed :size="14" />
          定位
        </button>
      </div>
      <div class="bp-line">
        <button
          v-for="[x, y, title] in [
            [0, 0, '赤道'],
            [0, 90, '北极'],
            [0, -90, '南极'],
            [180, 0, '180° 经线'],
            [0, (rows.find((y) => y > 0)! + 0.5) * 0.36, '首条回归线'],
          ]"
          :key="title"
          class="bp-button"
          @click="aim(+x, +y)"
        >
          {{ title }}
        </button>
      </div>
      <div class="bp-caption">
        {{ coords(cursor) }}　{{
          Math.abs(cursor.y) === 250
            ? '极点共位'
            : cells(cursor.y) + ' 格 / 圈，东西间距 ' + fmt(rowMeters(cursor.y), 3) + ' m'
        }}　橙色虚线标记纬带分界
      </div>
      <div v-if="candidate || pending" class="bp-well">
        <div class="bp-line">
          <ItemIcon v-if="tool.item" :id="tool.item" :size="26" />
          <strong>{{ action }}</strong>
          <button class="bp-button" @click="edit?.rotate()">旋转 {{ fmt(tool.yaw) }}°</button>
          <span v-if="spacing" class="bp-caption">
            同型东西最小间距 {{ spacing.steps }} 格 · {{ fmt(spacing.meters) }} m
          </span>
          <button class="bp-button primary bp-right" :disabled="!candidate || !!candidate.error" @click="placeHere">
            在此放置 × {{ candidate?.delta.put.length ?? count }}
          </button>
        </div>
        <div v-if="pending" class="bp-caption">{{ pending }}</div>
        <div v-else-if="candidate" :class="candidate.error ? 'bp-warn' : 'bp-cyan'">
          {{ candidate.error || '当前点位通过碰撞检查' }}
          <span v-if="candidate.links">
            　分拣器可接驳 {{ candidate.links.matched }}/{{ candidate.links.expected }}
          </span>
        </div>
      </div>
    </template>
    <template v-else>
      <div class="bp-line">
        <input
          v-model="query"
          class="search"
          placeholder="建筑名称、#编号、物品 ID、配方或备注"
          @input="page = 60"
          @keydown.enter="results[0] && locate(results[0].id, true)"
        />
        {{ results.length }} 条结果
      </div>
      <div v-for="n in results.slice(0, page)" :key="n.id" class="bp-line hit">
        <ItemIcon :id="n.item" :size="29" />
        <strong>{{ info(n.item).name }}</strong>
        <span class="bp-dim">#{{ n.id }}</span>
        <span class="bp-cyan">{{ recipeOf(n)?.name || n.plan?.note }}</span>
        <span class="bp-right">{{ coords(n) }}</span>
        <button class="bp-button" @click="locate(n.id)">定位</button>
        <button class="bp-button primary" @click="locate(n.id, true)">
          <Settings2 :size="13" />
          设置
        </button>
      </div>
      <button v-if="page < results.length" class="bp-button" @click="page += 60">继续显示</button>
    </template>
  </PanelFrame>
</template>

<style scoped lang="scss">
.map {
  width: 100%;
  background: radial-gradient(circle at 50% 45%, rgb(16 58 94 / 0.92), rgb(3 13 30 / 0.96));
  border: 1px solid rgb(116 212 246 / 0.44);
  box-shadow: inset 0 0 24px rgb(46 164 218 / 0.16);
  cursor: crosshair;
}
.hit {
  padding: 4px 8px;
  background: linear-gradient(96deg, rgb(10 28 46 / 0.8), rgb(7 19 34 / 0.7));
  border: 1px solid rgb(112 194 232 / 0.18);
  border-left: 2.5px solid rgb(104 212 246 / 0.56);
  font-size: 12px;
  margin: 3px 0;
  white-space: nowrap;
  .bp-cyan {
    overflow: hidden;
    max-width: 112px;
    text-overflow: ellipsis;
  }
}
.search {
  flex: 1;
}
.bp-tabs .bp-right {
  display: flex;
  align-items: center;
  gap: 5px;
}
</style>
