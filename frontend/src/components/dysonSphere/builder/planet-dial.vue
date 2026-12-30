<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {frame, normal, point, surface, wrap} from '../../../packages/blueprint-builder/planet'
import {isBelt, isStation} from '../../../packages/blueprint-builder/catalog'
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'

// =============== 球面导航仪 ===============
// 正交投影跟随相机经纬和方位，金色表示建筑，青色表示传送带。点击显示半球任一位置即可移动镜头。
const {hud, work, ui, edit, options, command, tool} = useBuilder()
const map = ref<HTMLCanvasElement>()
// 实录 55–59 秒在建筑与窗口间移动鼠标，坐标保持不变。选择模式跟随视点，施工时显示实际落点。
const aiming = computed(() => ui.panel === 'none' && ['belt', 'arm', 'place', 'move', 'paste'].includes(tool.mode))
// 全球定位时读出指向位置。点击塔冠与点击基座应显示同一坐标。
const position = computed(() =>
  (aiming.value || (hud.camera.distance > 300 && tool.mode === 'select' && ui.panel === 'none')) && hud.pin
    ? hud.pin
    : hud.camera,
)
const height = computed(() => (aiming.value ? (hud.pin?.h ?? tool.level) : hud.camera.elevation))
const degrees = (n: number) => {
  const minutes = Math.round(Math.abs(n * 0.36) * 60)
  return Math.floor(minutes / 60) + '° ' + String(minutes % 60).padStart(2, '0') + '′'
}
const lat = computed(() => degrees(position.value.y) + (position.value.y < 0 ? ' 南' : ' 北'))
const lon = computed(() => degrees(wrap(position.value.x)) + (wrap(position.value.x) < 0 ? ' 西' : ' 东'))
const zone = computed(() =>
  Math.abs(position.value.y) > 210 ? '寒带' : Math.abs(position.value.y) > 80 ? '温带' : '热带',
)
const basis = () => frame(point(hud.camera.x, hud.camera.y), hud.camera.azimuth)
// 固定经纬线只计算一次。镜头运动时投影缓存的建筑样本，只有图纸变化才重新采样全图。
const northPole = normal({x: 0, y: 250})
const lines = Array.from({length: 59}, (_, i) =>
  Array.from({length: i < 40 ? 63 : 126}, (_, j) =>
    normal(i < 40 ? {x: i * 25 - 500, y: j * 8 - 250} : {x: j * 8 - 500, y: (i - 40) * 25 - 225}),
  ),
)
const markers = computed(() => {
  void ui.geometryRevision
  const samples = []
  const stride = Math.ceil(work.value.nodes.size / 3500)
  let index = 0
  for (const {center, node} of work.value.spatial.entries.values()) {
    if (stride > 1 && index++ % stride && !isStation(node)) continue
    const color = isBelt(node) ? '#4be2ff' : isStation(node) ? '#ffa136' : '#ffe682'
    const size = isBelt(node) ? 1.3 : isStation(node) ? 4 : 2.3
    samples.push({pos: center.clone().setLength(56), color, size})
  }
  return samples
})
let ticket = 0
function schedule() {
  if (!ticket) ticket = requestAnimationFrame(draw)
}
function draw() {
  ticket = 0
  const c = map.value?.getContext('2d')
  if (!c || !ui.active) return
  c.setTransform(2, 0, 0, 2, 128, 128)
  c.clearRect(-64, -64, 128, 128)
  const f = basis()
  // 星球大气光晕与立体球体底色
  const glow = c.createRadialGradient(-20, -22, 4, 0, 0, 58)
  glow.addColorStop(0, 'rgba(102, 172, 210, 0.36)')
  glow.addColorStop(0.58, 'rgba(40, 72, 108, 0.52)')
  glow.addColorStop(0.88, 'rgba(50, 111, 142, 0.32)')
  glow.addColorStop(1, 'rgba(158, 222, 241, 0.72)')
  c.fillStyle = glow
  c.beginPath()
  c.arc(0, 0, 56, 0, Math.PI * 2)
  c.fill()
  // 球体右下暗面体积感
  const shade = c.createRadialGradient(22, 24, 6, 12, 14, 58)
  shade.addColorStop(0, 'rgba(2, 9, 22, 0.44)')
  shade.addColorStop(0.65, 'rgba(2, 9, 22, 0.14)')
  shade.addColorStop(1, 'transparent')
  c.fillStyle = shade
  c.beginPath()
  c.arc(0, 0, 56, 0, Math.PI * 2)
  c.fill()
  c.strokeStyle = 'rgba(166, 244, 255, 0.78)'
  c.lineWidth = 0.85
  c.stroke()
  c.save()
  c.clip()
  c.strokeStyle = 'rgba(169, 216, 237, 0.32)'
  c.lineWidth = 0.45
  c.setLineDash([1.4, 2.6])
  c.beginPath()
  for (let idx = 0; idx < lines.length; idx++) {
    if (idx === 49) continue
    const line = lines[idx]
    let visible = false
    for (const p of line) {
      if (p.dot(f.up) < 0) {
        visible = false
        continue
      }
      const x = 56 * p.dot(f.right),
        y = -56 * p.dot(f.north)
      if (visible) c.lineTo(x, y)
      else c.moveTo(x, y)
      visible = true
    }
  }
  c.stroke()
  // 赤道亮线
  c.setLineDash([])
  c.strokeStyle = 'rgba(160, 227, 240, 0.4)'
  c.lineWidth = 0.75
  c.beginPath()
  let eqVisible = false
  for (const p of lines[49]) {
    if (p.dot(f.up) < 0) {
      eqVisible = false
      continue
    }
    const x = 56 * p.dot(f.right),
      y = -56 * p.dot(f.north)
    if (eqVisible) c.lineTo(x, y)
    else c.moveTo(x, y)
    eqVisible = true
  }
  c.stroke()
  for (const {pos, color, size} of markers.value) {
    if (pos.dot(f.up) < 0) continue
    c.fillStyle = color
    c.fillRect(pos.dot(f.right) - size * 0.5, -pos.dot(f.north) - size * 0.5, size, size)
  }
  // 中心视点准星
  c.strokeStyle = 'rgba(255, 224, 146, 0.92)'
  c.lineWidth = 0.8
  c.beginPath()
  c.moveTo(-5, 0)
  c.lineTo(-2.4, 0)
  c.moveTo(2.4, 0)
  c.lineTo(5, 0)
  c.moveTo(0, -5)
  c.lineTo(0, -2.4)
  c.moveTo(0, 2.4)
  c.lineTo(0, 5)
  c.stroke()
  c.fillStyle = '#ffffff'
  c.beginPath()
  c.arc(0, 0, 1.4, 0, Math.PI * 2)
  c.fill()
  c.restore()
  // 随相机方位角旋转的指北标
  const nx = northPole.dot(f.right),
    ny = -northPole.dot(f.north)
  const nLen = Math.hypot(nx, ny)
  if (nLen > 0.05) {
    const ux = nx / nLen,
      uy = ny / nLen
    c.save()
    c.translate(ux * 60, uy * 60)
    c.rotate(Math.atan2(uy, ux) + Math.PI / 2)
    c.fillStyle = '#8ef4ff'
    c.beginPath()
    c.moveTo(0, -3.4)
    c.lineTo(-2.6, 1.6)
    c.lineTo(2.6, 1.6)
    c.closePath()
    c.fill()
    c.restore()
  }
}
function navigate(e: MouseEvent) {
  const box = map.value!.getBoundingClientRect()
  const x = ((((e.clientX - box.left) / box.width) * 2 - 1) * 64) / 56
  const y = ((1 - (2 * (e.clientY - box.top)) / box.height) * 64) / 56
  const d = x * x + y * y
  if (d > 1) return
  const f = basis()
  const p = surface(
    f.up
      .multiplyScalar(Math.sqrt(1 - d))
      .addScaledVector(f.right, x)
      .addScaledVector(f.north, y),
    0,
  )
  edit.value?.goTo(p, Math.min(hud.camera.distance, 48))
}
watch([() => ui.geometryRevision, () => hud.camera, () => ui.active], schedule)
onMounted(schedule)
onBeforeUnmount(() => cancelAnimationFrame(ticket))
</script>

<template>
  <!-- ~ 左下行星投影导航仪 -->
  <!-- * 说明：复刻戴森球计划左下星体雷达、赤道指北仪与外环三枚轨道功能钮 -->
  <!-- * 交互：点击导航仪重新定位，三个圆钮切换全球、正北和性能计数 -->
  <div class="bp-planet">
    <button class="planet-title" title="按经纬度定位或放置　J" @click="command('planet')">
      {{ options.landscape ? '蓝图星球' : '白模星球' }} · 200
    </button>
    <canvas
      ref="map"
      width="256"
      height="256"
      aria-label="星球小地图"
      title="点击小地图定位"
      @click="navigate"
    ></canvas>
    <button class="location" title="按经纬度定位或放置　J" @click="command('planet')">
      <span>{{ lat }}</span>
      <span>{{ lon }}</span>
      <hr />
      <strong>{{ zone }}</strong>
      <span>{{ position.y > 249.99 || position.y < -249.99 ? '极点' : +height.toFixed(2) + ' 层' }}</span>
    </button>
    <button
      class="globe"
      :class="{on: hud.camera.distance > 300}"
      title="全球视角　M"
      aria-label="全球视角"
      @click="command('globe')"
    >
      <svg
        width="35"
        height="35"
        viewBox="-20 -20 40 40"
        fill="none"
        stroke="currentColor"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <circle r="18.5" stroke-width="1.3" />
        <path
          d="M0-18.5 16-9.25V9.25L0 18.5-16 9.25V-9.25Z M0-18.5 9.25-16 9.25-5.34 0-10.68-9.25-5.34V-16L0-18.5M0-10.68V-18.5"
          stroke-width=".8"
        />
        <g v-for="n in 6" :key="n" :transform="'rotate(' + n * 60 + ')'">
          <path d="M-9.25-16H9.25L0-10.68Z M-9.25-16V-5.34L0-10.68V-18.5" stroke-width=".75" />
        </g>
        <circle r="8.5" fill="currentColor" stroke="none" />
        <path
          d="M-6.6-4.5-3.8-6.6-.6-6-2.2-3.7-4.2-3.2-4.7-.6-6 .3-7.5-2zM-1.8-1 1.2-3.3 3.8-2.4 4.4.5 2.8 1.1 1.6 4.1.3 5.8-1.3 4.8-1.7 2.7-3.4 1.6ZM3.9-6 6.4-4.2 7.3-1.5 5.5-.9 4-3.4 2.1-4.5z"
          fill="#46596b"
          stroke="none"
        />
      </svg>
      <kbd>M</kbd>
    </button>
    <button class="north" title="正北俯视　N" aria-label="正北俯视" @click="command('north')">
      <svg viewBox="-14 -14 28 28" width="23" height="23" fill="none" stroke="currentColor" aria-hidden="true">
        <circle r="12" stroke-width="1" stroke-dasharray="31 3 9 1 28 3" />
        <circle r="8.2" stroke-width=".8" />
        <g fill="currentColor" stroke="none">
          <circle r="4.5" />
          <circle cx="7" cy="-4.3" r="1.8" />
          <circle cx="8" cy="8.9" r="2" />
          <circle cx="-11.8" cy=".7" r="1.3" />
        </g>
      </svg>
      <kbd>N</kbd>
    </button>
    <button
      class="meter"
      :class="{on: options.stats}"
      title="渲染统计"
      aria-label="渲染统计"
      @click="options.stats = !options.stats"
    >
      <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" aria-hidden="true">
        <path d="M4 15A7.5 7.5 0 0 1 5.8 4M11 3A7.5 7.5 0 0 1 16 15" stroke-width="1.8" />
        <path d="m6.8 1.5 5.1 9.2a1.4 1.4 0 0 1-2.6 1.2Z" fill="currentColor" stroke-width=".6" />
      </svg>
    </button>
  </div>
</template>

<style scoped lang="scss">
.bp-planet {
  position: absolute;
  pointer-events: auto;
  left: -2px;
  bottom: -63px;
  width: 210px;
  height: 232px;
  border-radius: 0 54% 50% 0;
  color: #bceeff;
  border: 1.4px solid rgb(167 237 255 / 0.79);
  background: linear-gradient(155deg, rgb(35 60 86 / 0.55), rgb(26 46 70 / 0.48));
  backdrop-filter: blur(9px);
  box-shadow: inset -2px 3px 14px rgb(105 195 243 / 0.24);
  button {
    position: absolute;
    text-shadow: 0 0 4px #53cde57a;
  }
  button:hover {
    color: #ffffff;
  }
  canvas {
    position: absolute;
    width: 138px;
    height: 138px;
    top: 25px;
    left: 3px;
    cursor: crosshair;
  }
  .planet-title {
    top: 10px;
    left: 13px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-weight: 650;
    font-size: 11px;
    letter-spacing: 0.04em;
    color: #dcf6ff;
    i {
      width: 5px;
      height: 5px;
      background: #7cf0ff;
      box-shadow: 0 0 6px #58e4ff;
      transform: rotate(45deg);
    }
  }
  .location {
    top: 108px;
    left: 147px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    font-size: 9px;
    line-height: 1.14;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: pre;
    color: #cbeeff;
    hr {
      width: 48px;
      border: 0;
      border-top: 1px solid rgb(118 208 242 / 0.36);
      margin: 4px 0;
    }
    strong {
      color: #bcfcff;
      font-weight: 650;
    }
  }
  .globe,
  .north,
  .meter {
    border: 1.5px solid rgb(148 232 255 / 0.76);
    border-radius: 50%;
    display: grid;
    place-items: center;
    color: #f2f7fb;
    background: rgb(81 101 117 / 0.75);
    backdrop-filter: blur(5px);
    box-shadow: inset 0 0 10px rgb(177 221 255 / 0.32);
    transition:
      border-color 0.14s,
      box-shadow 0.14s,
      background 0.14s;
    &:hover {
      border-color: #ffffff;
      background: radial-gradient(circle at 32% 28%, rgb(46 136 178 / 0.96), rgb(14 48 76 / 0.96) 76%);
      box-shadow:
        inset 0 0 10px rgb(120 236 255 / 0.45),
        0 0 12px rgb(76 220 255 / 0.62);
    }
    &.on {
      border-color: #9af4ff;
      color: #ffffff;
      background: radial-gradient(circle at 35% 30%, rgb(48 156 198 / 0.96), rgb(16 64 98 / 0.96));
      box-shadow:
        inset 0 0 10px rgb(156 246 255 / 0.55),
        0 0 12px rgb(86 226 255 / 0.68);
    }
    &:not(:hover) kbd {
      display: none;
    }
    kbd {
      position: absolute;
      right: -2px;
      bottom: -2px;
      min-width: 15px;
      height: 15px;
      padding: 0 3px;
      display: grid;
      place-items: center;
      border-radius: 50%;
      background: rgb(6 16 30 / 0.94);
      border: 1px solid rgb(134 228 255 / 0.72);
      color: #a6f6ff;
      font: 700 8.5px/1 var(--ds-font-display);
      text-shadow: none;
    }
  }
  .globe {
    width: 55px;
    height: 55px;
    top: -8px;
    right: 27px;
  }
  .north {
    width: 39px;
    height: 39px;
    top: 43px;
    right: -5px;
  }
  .meter {
    width: 30px;
    height: 30px;
    top: 93px;
    right: -14px;
  }
}
</style>
