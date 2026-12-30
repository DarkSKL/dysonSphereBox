<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {
  ArrowDown,
  ArrowUp,
  Boxes,
  ChevronDown,
  ClipboardPaste,
  Copy,
  Crosshair,
  LocateFixed,
  ListFilter,
  RefreshCw,
  MousePointer2,
  RotateCw,
  Trash2,
} from '@lucide/vue'
import {grade, byMachine, isArm, isBelt, isLab, isStation, label} from '../../../packages/blueprint-builder/catalog'
import {hasPowerPanel} from '../../../packages/blueprint-builder/generation'
import {manufacturing, recipeOf} from '../../../packages/blueprint-builder/production'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import DisplayMenu from './display-menu.vue'
import PanelFrame from './panel-frame.vue'
import InventoryGrid from './inventory-grid.vue'
import MachinePanel from './machine-panel.vue'
import StationPanel from './station-panel.vue'
import DevicePanel from './device-panel.vue'
import PowerPanel from './power-panel.vue'
import ConnectionPanel from './connection-panel.vue'

// =============== 当前设备窗口 ===============
// 小窗保留右侧视野，物流站展开并排物品清单。窄屏优先完整显示设置，物品清单可从环形菜单单开。
const {chosen, edit, ui, command, changeGrade, hasPack, showPack, paired} = useBuilder()
const expanded = ref(false),
  more = ref(false),
  onlyUsed = ref(false),
  sorted = ref(false),
  quick = ref(true)
watch([() => chosen.value?.id, () => ui.panel], () => {
  expanded.value = more.value = onlyUsed.value = sorted.value = false
})
const station = computed(() => isStation(chosen.value))
const machine = computed(() => chosen.value && byMachine.has(chosen.value.item))
// 资源设备和研究站按可用选项自适应高度，不套用实录中制造台背包的固定尺寸。
const adaptive = computed(
  () =>
    !station.value &&
    !power.value &&
    (!machine.value || (!!chosen.value && (!manufacturing(chosen.value.item) || isLab(chosen.value)))),
)
const power = computed(() => !expanded.value && chosen.value && hasPowerPanel(chosen.value.item))
const compact = computed(() => !expanded.value && (isBelt(chosen.value) || isArm(chosen.value)))
// 无配方时只显示制造头。研究站另有科技模式，始终允许打开产能设置。
const waiting = computed(() => {
  const node = chosen.value
  return !!node && manufacturing(node.item) && !isLab(node) && !recipeOf(node)
})
const left = computed(() => Math.max(14, Math.min(ui.width * 0.107, (ui.width - 1041) * 0.5)))
const width = computed(() => (station.value ? 428 : power.value ? 330 : machine.value ? 488 : 455))
const height = computed(() => {
  if (power.value) return 290
  if (station.value) return chosen.value?.item === 2104 ? 564 : 507
  if (machine.value) return waiting.value ? 214 : 625
  return 506
})
const start = computed(() => (paired.value ? left.value + (station.value ? 613 : 654) : ui.width * 0.08))
const top = computed(() =>
  machine.value
    ? // 55.31 和 101.4 秒设备窗起点相同，101.66 秒以后有一次手动拖动。
      ui.height * 0.177
    : station.value
      ? ui.height * 0.138
      : power.value
        ? ui.height * 0.27
        : (ui.height - height.value) * 0.5,
)
</script>

<template>
  <!-- ~ 物品清单 -->
  <!-- * 说明：与运输站并排展示图纸用料，清单可单独收起，不影响正在编辑的设备 -->
  <PanelFrame
    v-if="showPack"
    class="pack-window"
    :readable="!paired"
    :class="{'cover-pack': hasPack && !paired}"
    title="物品清单"
    :width="quick ? 610 : 488"
    :height="546"
    :x="left + (quick ? 0 : 122)"
    :y="ui.height * 0.185"
    :independent="hasPack"
    @dismiss="ui.packOpen = false"
    @position="ui.packWindow = $event"
  >
    <template #tools>
      <button
        :title="onlyUsed ? '显示全部物品' : '仅看已用'"
        aria-label="仅看已用"
        :aria-pressed="onlyUsed"
        @click="onlyUsed = !onlyUsed"
      >
        <ListFilter :size="14" :stroke-width="2.5" />
      </button>
      <button
        :title="sorted ? '恢复原排列' : '按图鉴整理物品'"
        aria-label="按图鉴整理物品"
        :aria-pressed="sorted"
        @click="sorted = !sorted"
      >
        <RefreshCw :size="12" :stroke-width="2.6" />
      </button>
    </template>
    <InventoryGrid v-model:quick-visible="quick" extra :only-used="onlyUsed" :sorted="sorted" />
  </PanelFrame>

  <!-- ~ 选中建筑 -->
  <!-- * 交互：传送带、分拣器先展示紧凑面板。完整窗口右上角包含建筑操作和关闭按钮 -->
  <template v-if="chosen && ui.panel === 'entity'">
    <ConnectionPanel v-if="compact" :key="chosen.id" :node="chosen" @expand="expanded = true" />
    <PanelFrame
      v-else
      class="entity-frame"
      :avoid-target="
        chosen.item === 2020 || chosen.item === 2040 || (station && ui.stationTab === 'ports' && !showPack)
      "
      :readable="!paired"
      :drag-body="machine"
      @position="ui.entityWindow = $event"
      :class="{'power-frame': power}"
      :fit="adaptive"
      :key="chosen.id"
      :title="label(chosen)"
      :width="width"
      :height="height"
      :x="start"
      :y="top"
    >
      <template #tools>
        <DisplayMenu :node="chosen" @open="more = false" />
        <button
          class="bp-reopen"
          v-if="hasPack && !showPack"
          title="物品清单 [E]"
          aria-label="展开物品清单"
          @click="ui.packOpen = true"
        >
          <Boxes :size="14" />
        </button>
        <button
          class="bp-tool-trigger"
          title="建筑操作"
          aria-label="建筑操作"
          :aria-expanded="more"
          @click="more = !more"
        >
          <ChevronDown :size="15" :stroke-width="3" />
        </button>
        <div v-if="more" class="bp-tool-menu" @click="more = false">
          <button v-if="power" @click="expanded = true">
            <Boxes :size="14" />
            详细设置
          </button>
          <button v-if="expanded && hasPowerPanel(chosen.item)" @click="expanded = false">
            <Boxes :size="14" />
            电网信息
          </button>
          <button @click="edit?.focus()">
            <Crosshair :size="14" />
            聚焦建筑
            <kbd>F</kbd>
          </button>
          <button v-if="grade(chosen.item, 1)" @click="changeGrade([chosen], 1)">
            <ArrowUp :size="14" />
            升级
          </button>
          <button v-if="grade(chosen.item, -1)" @click="changeGrade([chosen], -1)">
            <ArrowDown :size="14" />
            降级
          </button>
          <button @click="edit?.rotate()">
            <RotateCw :size="14" />
            旋转
            <kbd>R</kbd>
          </button>
          <button @click="edit?.settingsCopy(chosen)">
            <Copy :size="14" />
            复制设置
            <kbd>&lt;</kbd>
          </button>
          <button @click="edit?.settingsPaste([chosen])">
            <ClipboardPaste :size="14" />
            粘贴设置
            <kbd>&gt;</kbd>
          </button>
          <button @click="edit?.part(chosen.item, chosen)">
            <MousePointer2 :size="14" />
            复制建造
            <kbd>Q</kbd>
          </button>
          <button @click="edit?.copy(true)">
            <LocateFixed :size="14" />
            移动
          </button>
          <button class="bp-warn" @click="command('delete')">
            <Trash2 :size="14" />
            拆除
            <kbd>Del</kbd>
          </button>
        </div>
      </template>
      <StationPanel v-if="station" :node="chosen" />
      <PowerPanel v-else-if="power" :node="chosen" />
      <MachinePanel v-else-if="machine" :node="chosen" :waiting="waiting" />
      <DevicePanel v-else :node="chosen" />
    </PanelFrame>
  </template>
</template>

<style scoped lang="scss">
.bp-tool-menu {
  position: absolute;
  right: 0;
  top: 26px;
  width: 156px;
  padding: 5px;
  background: linear-gradient(155deg, rgb(10 24 40 / 0.96), rgb(6 14 26 / 0.97));
  border: 1px solid rgb(120 214 246 / 0.54);
  clip-path: polygon(7px 0, 100% 0, 100% calc(100% - 7px), calc(100% - 7px) 100%, 0 100%, 0 7px);
  box-shadow:
    0 10px 24px rgb(0 5 15 / 0.72),
    inset 0 0 14px rgb(56 174 224 / 0.1);
  backdrop-filter: blur(12px);
  > button {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    width: 100%;
    padding: 4px 9px;
    gap: 8px;
    font-size: 12px;
    height: 27px;
    color: #d8f4ff;
    &:hover {
      background: rgb(46 138 184 / 0.34);
      color: #ffffff;
    }
  }
  kbd {
    margin-left: auto;
    color: #8cb2c9;
    font: 600 10.5px var(--ds-font-display);
  }
}
</style>
