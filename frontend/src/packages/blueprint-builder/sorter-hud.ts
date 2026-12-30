import type {PlanetRig} from './camera'
import type {Hud} from './interaction'
import {slotFace, slotPad} from './connections'
import {clamp} from './planet'
import type {Rect} from './picking'

// =============== 分拣器接驳提示 ===============
/** 编辑器与嵌入页共用同一套取放状态。相邻槽可改选，停留在已锁定的槽上不会把它作为另一端。 */
export function sorterStage(hud: Hud) {
  if (hud.bad) return 'blocked'
  if (hud.sorter) return 'ready'
  const c = hud.contact
  if (c?.first && (!c.target || (c.first.id === c.target.id && c.first.slot === c.target.slot))) return 'locked'
  return c?.target ? 'aim' : 'free'
}

type HudSize = {width: number; height: number; scale: number}

// 竖向分栏用两侧圆盘之间的剩余宽度加大快捷键，横向小窗保留栏高。
export function dockScale(ui: HudSize) {
  return Math.max(1, Math.min(0.8 / ui.scale, (ui.width - 470) / 610, ui.height / 900))
}

// 画布、工具提示和窗口可能采用不同缩放比例。按屏幕像素避让真实槽位和方向窗，最后换回界面坐标。
export function contactLayout(hud: Hud, rig: PlanetRig, ui: HudSize, keys: number, hintZoom: number) {
  const p = hud.pointer
  if (!p) return
  const w = ui.width * ui.scale,
    h = ui.height * ui.scale
  const scale = Math.max(ui.scale, Math.min(0.94, w / 410))
  const guide = hud.sorter
  const occupied: Rect[] = []
  const near = (x: number, y: number, r: number) => occupied.push({x: x - r, y: y - r, w: r * 2, h: r * 2})
  near(p.x, p.y, 22 * scale)
  // 拖动中首端尚未写入 hud.first，两种手势都从当前施工预览读取端点。
  for (const pin of [hud.contact?.first, hud.contact?.target]) {
    if (!pin) continue
    const pt = rig.screen(slotPad(pin, slotFace.lift))
    if (pt.visible) near(pt.x, pt.y, clamp(0.69 / rig.pixel, 13, 125))
  }
  if (keys && ui.width > 1080) {
    const unit = ui.scale * hintZoom
    occupied.push({x: w - 168 * unit, y: h * 0.29, w: 168 * unit, h: keys * 28 * unit})
  }
  const dock = ui.scale * dockScale(ui)
  occupied.push({x: w / 2 - 330 * dock, y: h - 180 * dock, w: 660 * dock, h: 180 * dock})
  // 首选锚点侧面，空间不足时翻到另一侧或上下方。不能更改光标、吸附或实际端点。
  function place(x: number, y: number, width: number, height: number, gap: number) {
    const rw = width * scale,
      rh = height * scale
    let left = 0,
      top = 0,
      best = Infinity
    for (const [a, b] of [
      [x + gap, y - rh * 0.6],
      [x - gap - rw, y - rh * 0.6],
      [x - rw * 0.5, y - gap - rh],
      [x - rw * 0.5, y + gap],
      [x + gap, y - gap - rh],
      [x - gap - rw, y - gap - rh],
      [x + gap, y + gap],
      [x - gap - rw, y + gap],
    ]) {
      const u = clamp(a, 5, Math.max(5, w - rw - 5)),
        v = clamp(b, 5, Math.max(5, h - rh - 5))
      let score = Math.abs(a - u) + Math.abs(b - v)
      for (const rect of occupied) {
        const overlapX = Math.min(u + rw, rect.x + rect.w) - Math.max(u, rect.x)
        const overlapY = Math.min(v + rh, rect.y + rect.h) - Math.max(v, rect.y)
        if (overlapX > 0 && overlapY > 0) score += overlapX * overlapY
      }
      if (score < best) {
        best = score
        left = u
        top = v
        if (!best) break
      }
    }
    occupied.push({x: left - 4, y: top - 4, w: rw + 8, h: rh + 8})
    return {
      left: left / ui.scale + 'px',
      top: top / ui.scale + 'px',
      transform: 'scale(' + scale / ui.scale + ')',
      transformOrigin: '0 0',
    }
  }
  const margin = hud.contact?.target ? clamp(0.74 / rig.pixel, 25 * scale, 133) : 25 * scale
  // 实录 81、124 秒的方向和过滤浮层跟随两端中点。错误原因由指针说明，避免在无效落点显示速度。
  const panel =
    guide && !hud.bad
      ? place(
          guide.x,
          guide.y,
          guide.options.length ? 77 + Math.max(123, guide.options.length * 38 + 10) : 73,
          guide.options.length ? 91 : 84,
          Math.max(72 * scale, margin),
        )
      : undefined
  const extra = hud.beltHeight ? (hud.beltHeight.slope ? 32 : 16) : 0
  const cursor = place(p.x, p.y, hud.bad ? 180 : 139, 43 + extra, margin)
  return {cursor, panel, zoom: scale / ui.scale}
}
