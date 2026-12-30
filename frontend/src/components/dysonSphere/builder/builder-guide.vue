<script setup lang="ts">
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {Globe} from '@lucide/vue'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {info} from '../../../packages/blueprint-builder/catalog'
import {manufacturing} from '../../../packages/blueprint-builder/production'
import ItemIcon from './item-icon.vue'
import avatar from '../../../assets/images/blueprint-builder/advisor.webp'

// =============== 建造引导 ===============
// 图框、文案和静态头像依据用户实录 81.83、121.5、176.42 和 186 秒。
// 无线输电塔只说明可验证的供电功能。全球和粘贴是编辑器操作，保留对应的工具图标。
const props = defineProps<{hidden: boolean}>()
const {ui, hud, tool, chosen, recent, options, work} = useBuilder()
type Lesson = 'belt' | 'splitter' | 'copy' | 'tower'
const current = ref<Lesson>()
const shown = new Set<Lesson>()
function present(next: Lesson) {
  if (!options.tips || shown.has(next)) return
  shown.add(next)
  current.value = next
}
watch(
  () => [chosen.value?.id, chosen.value?.recipe] as const,
  ([id, recipe], [last, previous]) => {
    if (id === last && recipe && recipe !== previous && chosen.value && manufacturing(chosen.value.item))
      present('copy')
  },
)
watch(recent, (changes) => {
  for (const {amount, item} of changes) {
    if (amount <= 0) continue
    if (item === 2202) present('tower')
    else if (item === 2020) present('splitter')
  }
})
watch(
  () => tool.mode === 'belt' && (!!hud.anchor || tool.level > 0),
  (active) => {
    if (active) present('belt')
  },
)
watch(
  () => tool.mode === 'place' && tool.item === 2020,
  (active) => {
    if (active) present('splitter')
  },
)
watch(
  () => work.value,
  (w) => {
    if (!w) return
    current.value = undefined
    dismissed.value = ''
  },
)
const context = computed(() => {
  if (hud.camera.distance > 300 && tool.mode === 'select') return 'globe'
  if (tool.mode === 'paste' || tool.mode === 'move') return 'paste'
  return ''
})
const dismissed = ref('')
watch(context, () => (dismissed.value = ''))
const guide = computed(() => (context.value ? (dismissed.value === context.value ? '' : context.value) : current.value))
const visible = computed(
  () => options.tips && !props.hidden && ui.active && ui.panel === 'none' && ui.width > 1130 && !!guide.value,
)
const wide = computed(() => guide.value === 'belt' || !!context.value)
const tower = computed(() => info(2202))
function dismiss() {
  if (context.value) dismissed.value = context.value
  else current.value = undefined
}
let timer = 0
watch(
  [guide, visible],
  () => {
    window.clearTimeout(timer)
    if (guide.value === 'globe' && visible.value) timer = window.setTimeout(dismiss, 8000)
    else if (current.value && visible.value && !context.value) timer = window.setTimeout(dismiss, 20000)
  },
  {immediate: true},
)
onBeforeUnmount(() => window.clearTimeout(timer))
</script>
<template>
  <!-- ~ 操作提示 -->
  <!-- * 交互：单击提示右下角收起，斜杠控制整组按键与教学提示 -->
  <aside v-if="visible" class="assistant-tip" :class="{wide}" :data-guide="guide" aria-live="polite">
    <div class="message">
      <svg viewBox="0 0 405 96" preserveAspectRatio="none" aria-hidden="true" class="frame">
        <defs>
          <linearGradient id="builder-lesson" x2="0" y2="1">
            <stop stop-color="#355675" stop-opacity=".92" />
            <stop offset=".08" stop-color="#294463" stop-opacity=".86" />
            <stop offset="1" stop-color="#182345" stop-opacity=".57" />
          </linearGradient>
        </defs>
        <path d="M1 86V26Q1 2 27 2H383Q353 58 404 95H9Q1 95 1 86Z" fill="url(#builder-lesson)" />
        <g fill="none" stroke="#addfff" stroke-width="1.4">
          <path d="M1 38V25Q1 2 28 2H383Q354 60 403 94" />
          <path d="M1 25Q1 2 28 2" stroke="#c9fbff" stroke-width="3" />
          <path d="M32 1H102L114 5H366M1 87Q1 95 10 95" opacity=".42" />
        </g>
      </svg>
      <div class="copy">
        <template v-if="guide === 'belt'">
          在搭建传送带时，只要确定好传送带的
          <b>起始点</b>
          和
          <b>终点</b>
          就可以了。另外，使用
          <b>[↑]</b>
          可以将传送带升高一级，传送带升高后使用
          <b>[↓]</b>
          可以将传送带下降一级，按
          <b>[Num 0]</b>
          可以将传送带的搭建高度重置至地面。如果不想传送带吸附到建筑，可以尝试按住
          <b>[SHIFT]</b>
          键。
        </template>
        <template v-else-if="guide === 'splitter'">
          四向分流器，它可以对通过的货物进行分流，或者均衡多条传送带上的货物。分流速度取决于传送带的速度，使用
          <b>[Tab]</b>
          键可以切换不同的样式，点击分流器可以设置优先级和过滤器。
        </template>
        <template v-else-if="guide === 'copy'">
          设置好配方后，可以使用
          <b>[&lt;]</b>
          键来复制当前建筑的配方，
          <b>[&gt;]</b>
          键将该配方粘贴给下一个需要设置相同配方的建筑。
        </template>
        <template v-else-if="guide === 'tower'">
          你建造了一个无线输电塔，这种输电塔感应距离更长，适合远距离电力传输。
          <b>连接长度 {{ tower.reach }} m，覆盖范围 {{ tower.radius }} m。</b>
        </template>
        <template v-else-if="guide === 'globe'">
          点击建筑可聚焦，点击地表进入当地施工。可在
          <b>建造偏好</b>
          中切换地貌和云层。
        </template>
        <template v-else>
          逐点吸附时会按目标纬圈重新排布。按住
          <b>[SHIFT]</b>
          保留球面距离和相对朝向。红色标出冲突位置。
        </template>
      </div>
      <button title="收起操作提示" aria-label="收起操作提示" @pointerdown.stop @click.stop="dismiss">
        <svg width="16" height="22" viewBox="0 0 16 22" aria-hidden="true">
          <rect x="2" y="1" width="12" height="19" rx="6" fill="#426981" stroke="currentColor" />
          <path fill="currentColor" d="M2 11V7Q2 2 7 1V11Z" />
          <path d="M8 1V7M9 1V7" stroke="#29465a" />
        </svg>
      </button>
    </div>
    <div class="portrait">
      <img v-if="!context" :src="avatar" alt="" draggable="false" />
      <Globe v-else-if="guide === 'globe'" :size="50" :stroke-width="1.2" color="#b4e9ff" aria-hidden="true" />
      <ItemIcon v-else :id="tool.item || 2003" :size="54" />
    </div>
  </aside>
</template>
<style scoped lang="scss">
.assistant-tip {
  position: absolute;
  right: 11.65%;
  top: 9px;
  display: flex;
  align-items: flex-start;
  color: #edf7ff;
  pointer-events: none;
  --width: 329px;
  &.wide {
    --width: 406px;
  }
}
.message {
  position: relative;
  width: var(--width);
  margin-top: 12px;
  min-height: 96px;
}
.frame {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  filter: drop-shadow(0 0 3px #1b467e66);
}
.copy {
  position: relative;
  padding: 20px 52px 16px 21px;
  font-size: 10.95px;
  line-height: 14.25px;
  /* 中西文按键标签间保留紧凑字距，避免末尾的“键”被挤出第四行。 */
  word-spacing: -0.245em;
  letter-spacing: 0.03px;
  font-weight: 650;
  text-indent: 2em;
  color: #f1f5fc;
  text-shadow: 0 1px 2px #000;
  b {
    word-spacing: 0;
    color: #a1f6ff;
    text-shadow: 0 0 4px #54cbea91;
    font-weight: 700;
    white-space: nowrap;
  }
}
.message button {
  position: absolute;
  right: 28px;
  bottom: 4px;
  pointer-events: auto;
  color: #c2eaff;
  display: grid;
  place-items: center;
  width: 24px;
  height: 25px;
  &:hover,
  &:focus-visible {
    color: white;
    filter: drop-shadow(0 0 4px #9feaff);
  }
}
.portrait {
  position: relative;
  display: grid;
  place-items: center;
  width: 100px;
  height: 100px;
  margin-left: -17px;
  border-radius: 50%;
  background: radial-gradient(circle, #162f49 58%, #5398bc96 60%, #163858a6 64%, #599ec031 70%);
  box-shadow: 0 0 10px #548dd84a;
  img {
    width: 83.33px;
    height: 91.67px;
    transform: translateY(-4px);
    border-radius: 50% 50% 50% 50%/56% 56% 44% 44%;
  }
}
</style>
