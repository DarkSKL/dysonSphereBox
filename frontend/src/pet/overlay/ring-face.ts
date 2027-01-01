import { tools } from '../catalog'

// 以球心为原点。六块扇区与命中区共用展开后的圆角轮廓，只有球窝尺寸变化时才重算。
export function sectorPath(inner: number, outer: number): string {
  const a = outer / 199
  const b = Math.min(inner / 97, outer / 111)
  return `M${-92*a} ${-176.4*a} A${outer} ${outer} 0 0 1 ${92*a} ${-176.4*a}
    Q${99*a} ${-172.6*a} ${93.9*a} ${-165.7*a} L${49.9*b} ${-89*b}
    Q${48*b} ${-84.5*b} ${43.2*b} ${-86.8*b} A${97*b} ${97*b} 0 0 0 ${-43.2*b} ${-86.8*b}
    Q${-48*b} ${-84.5*b} ${-49.9*b} ${-89*b} L${-93.9*a} ${-165.7*a}
    Q${-99*a} ${-172.6*a} ${-92*a} ${-176.4*a}Z`
}

// 同一组圆孔在盘面坐标系中排布，图标与背光都通过这组光孔透出。
function material(id: string) {
  return `<defs>
    <path id="${id}-tile" class="orbit-tile"/>
    <path id="${id}-sides" class="orbit-sides"/>
    <path id="${id}-guide" class="orbit-guide"/>
    <clipPath id="${id}-shape">
      ${tools.map((_, i) => `<use href="#${id}-tile" transform="rotate(${60 * i})"/>`).join('')}
    </clipPath>
    <linearGradient id="${id}-black" x1=".18" y1="0" x2=".81" y2="1">
      <stop stop-color="#121721"/><stop offset=".55" stop-color="#0a0d12"/>
      <stop offset="1" stop-color="#0d1117"/>
    </linearGradient>
    <linearGradient id="${id}-bevel" x1=".18" y1=".11" x2=".82" y2=".89">
      <stop stop-color="#dbe8f7"/><stop offset=".14" stop-color="#8793a4"/>
      <stop offset=".47" stop-color="#455060"/><stop offset=".84" stop-color="#202732"/>
      <stop offset="1" stop-color="#596470"/>
    </linearGradient>
    <linearGradient id="${id}-cover" x1=".11" y1="0" x2=".86" y2="1">
      <stop stop-color="#dfefff" stop-opacity=".045"/>
      <stop offset=".18" stop-color="#dfefff" stop-opacity=".012"/>
      <stop offset=".26" stop-color="#e9f4ff" stop-opacity=".05"/>
      <stop offset=".32" stop-color="#e9f4ff" stop-opacity=".025"/>
      <stop offset=".323" stop-color="#dcf1ff" stop-opacity=".005"/>
      <stop offset=".59" stop-color="#dcf1ff" stop-opacity="0"/>
      <stop offset=".86" stop-color="#bccedc" stop-opacity=".018"/>
      <stop offset="1" stop-color="#bccedc" stop-opacity="0"/>
    </linearGradient>
    <pattern id="${id}-board" patternUnits="userSpaceOnUse" width="2.9" height="2.9">
      <circle cx="1.45" cy="1.64" r=".88" fill="#242c36"/>
      <circle cx="1.45" cy="1.39" r=".86" fill="#030508"/>
    </pattern>
    <pattern id="${id}-holes" patternUnits="userSpaceOnUse" width="2.9" height="2.9">
      <circle cx="1.45" cy="1.39" r=".86" fill="white"/>
    </pattern>
    <mask id="${id}-emit" maskUnits="userSpaceOnUse" x="-200" y="-200" width="400" height="400">
      <rect x="-200" y="-200" width="400" height="400" fill="url(#${id}-holes)"/>
    </mask>
    <radialGradient id="${id}-source" class="orbit-source" gradientUnits="userSpaceOnUse" cx="0" cy="-60" r="150">
      <stop stop-color="#ffcf66" stop-opacity=".88"/>
      <stop offset=".14" stop-color="#ffb830" stop-opacity=".57"/>
      <stop offset=".38" stop-color="#ff9d13" stop-opacity=".20"/>
      <stop offset=".73" stop-color="#e67e00" stop-opacity=".064"/>
      <stop offset="1" stop-color="#e67e00" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="${id}-seam" x1="0" y1="0" x2="0" y2="1">
      <stop stop-color="#ffb830" stop-opacity=".27"/>
      <stop offset=".44" stop-color="#ffb830" stop-opacity=".63"/>
      <stop offset=".93" stop-color="#ffce66" stop-opacity=".85"/>
      <stop offset="1" stop-color="#fff4c2" stop-opacity=".4"/>
    </linearGradient>
    ${tools.map(([, icon], i) => `<g id="${id}-glyph-${i}" fill="none" stroke="currentColor"
      stroke-linejoin="round" stroke-linecap="round" transform="scale(1.9) translate(-12 -12)">${icon}</g>`).join('')}
  </defs>`
}

// 刻线和指示灯按局部零点排列，再与所在扇区一起转向。
const ticks = Array.from({ length: 17 }, (_, i) => {
  const step = i - 8
  if (Math.abs(step) <= 1) return ''
  const length = step % 4 === 0 ? 5.9 : 3.1
  return `<path d="M0 -189v${length}" transform="rotate(${step * 3.05})"/>`
}).join('')

// 刻度和指示灯随外圈一起缩放，球窝和盘面保留原尺寸。
function edge(i: number): string {
  return `<g class="orbit-edge" transform="rotate(${60 * i})">
    <g class="orbit-ticks">${ticks}</g>
    <path class="orbit-indicator" d="M0 -187v.01"/>
    <path class="orbit-indicator-core orbit-power" d="M0 -187v.01"/>
  </g>`
}

function tile(id: string, name: string, i: number) {
  const turn = `rotate(${60 * i})`
  const tileRef = `href="#${id}-tile" transform="${turn}"`
  return `<g class="orbit-key">
    <g class="orbit-face" aria-hidden="true">
      <use ${tileRef} class="orbit-joint"/>
      <g class="orbit-power">
        <use ${tileRef} fill="url(#${id}-source)" opacity=".12"/>
        <g mask="url(#${id}-emit)">
          <use ${tileRef} fill="url(#${id}-source)"/>
        </g>
        <use href="#${id}-sides" transform="${turn}" class="orbit-wire" stroke="url(#${id}-seam)"/>
      </g>
      <g transform="${turn}">
        <g class="orbit-rail">
          <use href="#${id}-guide" class="orbit-channel"/>
          <g class="orbit-power">
            <use href="#${id}-guide" class="orbit-filament"/>
            <use href="#${id}-guide" class="orbit-core"/>
          </g>
        </g>
      </g>
    </g>
    <use class="orbit-target" data-tool-id="${tools[i][2]}" ${tileRef} role="button" tabindex="0" aria-label="${name}" />
  </g>`
}

// 图标和点阵分层定位，整组淡入，光孔始终与底板对齐。
function symbol(id: string, name: string, i: number): string {
  const glyph = `href="#${id}-glyph-${i}"`
  return `<g class="orbit-icon">
    <g class="orbit-content">
      <g class="orbit-symbol">
        <use ${glyph} class="orbit-idle"/>
        <g class="orbit-power">
          <use ${glyph} class="orbit-bloom"/>
          <use ${glyph} class="orbit-light"/>
          <use ${glyph} class="orbit-hot"/>
        </g>
      </g>
      <text class="orbit-name" text-anchor="middle" dominant-baseline="central">${name}</text>
    </g>
    <g mask="url(#${id}-emit)">
      <g class="orbit-content">
        <g class="orbit-symbol"><use ${glyph} class="orbit-diode"/></g>
      </g>
    </g>
  </g>`
}

let nextId = 0
export function ringFace(): string {
  const id = 'orb-wheel-' + ++nextId
  const view = 'viewBox="-200 -200 400 400" xmlns="http://www.w3.org/2000/svg"'
  return `<div class="orbit-wheel">
    <svg class="orbit-back" ${view} aria-hidden="true">
      <circle class="orbit-base" r="198" fill="#030406"/>
    </svg>
    <div class="orbit-reveal">
      <svg ${view}>
        ${material(id)}
        <g clip-path="url(#${id}-shape)" aria-hidden="true">
          <circle r="200" fill="url(#${id}-black)"/>
          <circle r="200" fill="url(#${id}-board)"/>
        </g>
        <circle class="orbit-inner-rim" fill="none" stroke="url(#${id}-bevel)"/>
        ${tools.map(([name], i) => tile(id, name, i)).join('')}
      </svg>
      <svg class="orbit-ink" ${view} aria-hidden="true">
        ${tools.map(([name], i) => symbol(id, name, i)).join('')}
      </svg>
    </div>
    <svg class="orbit-bezel" ${view} aria-hidden="true">
      <g class="orbit-edges">${tools.map((_, i) => edge(i)).join('')}</g>
      <circle class="orbit-cover" r="198.5" fill="url(#${id}-cover)" stroke="url(#${id}-bevel)"/>
    </svg>
  </div>`
}
