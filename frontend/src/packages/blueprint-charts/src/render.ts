import {spriteFrame} from './sprites'
import {summarizeBuildingInventory} from './inventory'
import {drawInventoryPanel, inventoryPanelSize} from './inventory-panel'
import {drawRegistrationTicks, ensureChartFonts, resolveFloorplanPalette, type ChartFonts, type FloorplanPalette} from './theme'
import type {ChartSegment, FloorplanArea, FloorplanLayer, FloorplanScene, GridRect, RenderOptions} from './types'

// =============== 蓝图俯视图渲染器 ===============
// 说明：支持日间工程制图与夜间深空暗室两套配色，统一使用主应用自托管字体栈与右侧工程分析面板。
// 边界：图集保留零度朝向及每个模型相对于真实建筑原点的偏移（包括不对称模型）；自定义图层与图标的绘图状态各自隔离。

let atlasPromise: Promise<HTMLImageElement> | undefined
function loadAtlas() {
  if (!atlasPromise) {
    atlasPromise = new Promise<HTMLImageElement>((resolve, reject) => {
      const image = new Image()
      image.onload = () => resolve(image)
      image.onerror = () => reject(new Error('建筑俯视图集加载失败'))
      image.src = new URL('./assets/buildings.webp', import.meta.url).href
    }).catch((err: unknown) => { atlasPromise = undefined; throw err })
  }
  return atlasPromise
}

// 物品图鉴精灵图集为可选视觉增强；外部独立宿主未挂载该路径时静默降级为几何色标，不阻断出图。
let itemIconsPromise: Promise<HTMLImageElement | undefined> | undefined
function loadItemIcons() {
  if (!itemIconsPromise) {
    itemIconsPromise = new Promise<HTMLImageElement | undefined>(resolve => {
      const image = new Image()
      image.onload = () => resolve(image)
      image.onerror = () => resolve(undefined)
      image.src = './encyclopedia-icons/icons.webp'
    })
  }
  return itemIconsPromise
}

const heightBand = (height: number) => height < .45 ? 0 : height < 2.4 ? 1 : 2
export const defaultFloorplanLayers: Readonly<Record<FloorplanLayer, boolean>> = Object.freeze({
  grid: true, emptyRects: true, belts: true, sorters: true, buildings: true, stations: true,
  footprints: false, product: true, directions: false,
})
type Project = (x: number, y: number) => {x: number; y: number}

function arrow(ctx: CanvasRenderingContext2D, x: number, y: number, dx: number, dy: number, size: number) {
  const length = Math.hypot(dx, dy)
  if (length < 1e-6) return
  const u = dx / length * size, v = dy / length * size
  ctx.moveTo(x - u - .55 * v, y - v + .55 * u)
  ctx.lineTo(x, y)
  ctx.lineTo(x - u + .55 * v, y - v - .55 * u)
}

function links(ctx: CanvasRenderingContext2D, rows: readonly ChartSegment[], project: Project,
               accept: (s: ChartSegment) => boolean, color: string, width: number, arrows: boolean) {
  ctx.beginPath()
  for (const seg of rows) {
    if (!accept(seg)) continue
    const a = project(seg.from.x, seg.from.y), b = project(seg.to.x, seg.to.y)
    const dx = b.x - a.x, dy = b.y - a.y
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
    if (Math.hypot(dx, dy) < .1) {
      // 竖直升降的带段或零跨度分拣器在俯视投影中是一个点。
      ctx.moveTo(a.x - .55, a.y); ctx.lineTo(a.x + .55, a.y)
    } else if (arrows) {
      arrow(ctx, a.x + .72 * dx, a.y + .72 * dy, dx, dy, Math.min(3.7, Math.hypot(dx, dy) * .36))
    }
  }
  ctx.strokeStyle = color; ctx.lineWidth = width; ctx.stroke()
}

function tag(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  label: string,
  bg: string,
  border: string,
  textColor: string,
  box: GridRect,
  fonts: ChartFonts,
) {
  ctx.save()
  ctx.font = `600 10.5px ${fonts.ui}`
  const width = ctx.measureText(label).width + 10
  const height = 17
  x = Math.max(box.x + 2, Math.min(box.x + box.width - width - 2, x))
  y = Math.max(box.y + 2, Math.min(box.y + box.height - height - 2, y))
  ctx.fillStyle = bg
  ctx.fillRect(x, y, width, height)
  if (border !== bg) {
    ctx.strokeStyle = border
    ctx.lineWidth = 1
    ctx.strokeRect(x + 0.5, y + 0.5, width - 1, height - 1)
  }
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'left'
  ctx.fillStyle = textColor
  ctx.fillText(label, x + 5, y + height / 2 + 0.5)
  ctx.restore()
}

function gridLines(
  ctx: CanvasRenderingContext2D,
  box: GridRect,
  area: FloorplanArea,
  scale: number,
  project: Project,
  palette: FloorplanPalette,
  fonts: ChartFonts,
) {
  const target = 52 / scale, base = 10 ** Math.floor(Math.log10(target))
  const step = Math.max(1, ([1, 2, 5, 10].find(v => v * base >= target) ?? 10) * base)
  const majorEvery = step * 5
  ctx.save()
  ctx.font = `500 10px ${fonts.display}`
  ctx.fillStyle = palette.gridText
  ctx.lineWidth = 1

  // 细网格线与主网格线分开描边，提升大跨度读数辨识度
  ctx.beginPath()
  for (let x = 0; x <= area.width; x += step) {
    if (x % majorEvery === 0) continue
    const a = project(x, 0), b = project(x, area.height)
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
  }
  for (let y = 0; y <= area.height; y += step) {
    if (y % majorEvery === 0) continue
    const a = project(0, y), b = project(area.width, y)
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
  }
  ctx.strokeStyle = palette.gridLine
  ctx.stroke()

  ctx.beginPath()
  for (let x = 0; x <= area.width; x += majorEvery) {
    const a = project(x, 0), b = project(x, area.height)
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
  }
  for (let y = 0; y <= area.height; y += majorEvery) {
    const a = project(0, y), b = project(area.width, y)
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
  }
  ctx.strokeStyle = palette.gridMajorLine
  ctx.stroke()

  // 坐标刻度使用 Oxanium 等宽数字
  ctx.textBaseline = 'top'
  ctx.textAlign = 'center'
  for (let x = 0; x <= area.width; x += step) {
    const a = project(x, 0)
    ctx.fillText(String(x), a.x, Math.min(box.y + box.height + 5, a.y + 5))
  }
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'right'
  for (let y = 0; y <= area.height; y += step) {
    const a = project(0, y)
    ctx.fillText(String(y), a.x - 6, a.y)
  }
  ctx.restore()
}

function drawArea(
  ctx: CanvasRenderingContext2D,
  area: FloorplanArea,
  scene: FloorplanScene,
  box: GridRect,
  options: RenderOptions,
  layers: typeof defaultFloorplanLayers,
  palette: FloorplanPalette,
  fonts: ChartFonts,
  atlas?: HTMLImageElement,
) {
  const bounds = area.bounds
  const scale = Math.min(box.width / Math.max(1, bounds.width), box.height / Math.max(1, bounds.height))
  const left = box.x + (box.width - bounds.width * scale) / 2 - bounds.x * scale
  const bottom = box.y + (box.height + bounds.height * scale) / 2 + bounds.y * scale
  const project: Project = (x, y) => ({x: left + x * scale, y: bottom - y * scale})
  const origin = project(0, area.height)
  const plateW = area.width * scale
  const plateH = area.height * scale

  // 地图底板 + 工程框线 + 四角对准刻标
  ctx.fillStyle = palette.mapBg
  ctx.fillRect(origin.x, origin.y, plateW, plateH)
  if (layers.grid) gridLines(ctx, box, area, scale, project, palette, fonts)

  ctx.save()
  try {
    ctx.beginPath(); ctx.rect(box.x, box.y, box.width, box.height); ctx.clip()
    if (layers.emptyRects) {
      for (const [index, r] of area.emptyRects.entries()) {
        const a = project(r.x, r.y + r.height)
        ctx.fillStyle = index ? palette.emptyFillSub : palette.emptyFillMain
        ctx.fillRect(a.x, a.y, r.width * scale, r.height * scale)
        ctx.strokeStyle = index ? palette.emptyStrokeSub : palette.emptyStrokeMain
        ctx.lineWidth = index ? 1 : 1.6
        ctx.setLineDash(index ? [4, 3] : [])
        ctx.strokeRect(a.x, a.y, r.width * scale, r.height * scale)
      }
      ctx.setLineDash([])
    }
    const beltWidth = Math.max(1, Math.min(5, scale * .25))
    if (layers.belts) {
      for (const [height, colors] of palette.beltColors.entries()) {
        for (const [lv, color] of colors.entries()) {
          links(ctx, area.belts, project, s => s.itemId === 2001 + lv && heightBand(Math.max(s.from.z, s.to.z)) === height,
            color, beltWidth, layers.directions)
        }
      }
      for (const node of area.isolatedBelts) {
        const p = project(node.position.x, node.position.y), angle = node.yaw * Math.PI / 180
        ctx.save(); ctx.translate(p.x, p.y); ctx.rotate(angle)
        ctx.fillStyle = palette.beltColors[heightBand(node.position.z)][node.itemId - 2001]
        ctx.fillRect(-scale * .28, -scale * .44, scale * .56, scale * .88)
        if (layers.directions) {
          ctx.beginPath(); arrow(ctx, 0, -scale * .22, 0, -1, scale * .35)
          ctx.strokeStyle = palette.directionArrow; ctx.lineWidth = 1; ctx.stroke()
        }
        ctx.restore()
      }
      for (const link of area.transfers) {
        const p = project(link.position.x, link.position.y)
        ctx.fillStyle = palette.transferDot; ctx.beginPath(); ctx.arc(p.x, p.y, 3, 0, Math.PI * 2); ctx.fill()
        tag(ctx, p.x + 4, p.y - 14, `↔ ${link.otherArea}`, palette.transferTagBg, palette.transferTagBorder, palette.transferTagText, box, fonts)
      }
    }
    if (layers.sorters) {
      for (let lv = 0; lv < palette.sorterColors.length; lv++) {
        links(ctx, area.sorters, project, s => s.itemId === 2011 + lv, palette.sorterColors[lv], Math.max(1, beltWidth * .58),
          layers.directions || scale >= 10)
      }
    }
    if (layers.product && scene.product) {
      links(ctx, area.belts, project, s => s.highlighted, palette.productCasing, beltWidth + 2, false)
      links(ctx, area.belts, project, s => s.highlighted, palette.productCore, Math.max(.8, beltWidth * .52), layers.directions)
      links(ctx, area.sorters, project, s => s.highlighted, palette.productSorter, Math.max(1, beltWidth * .8), true)
      for (const node of area.isolatedBelts) {
        if (!node.highlighted) continue
        const p = project(node.position.x, node.position.y)
        ctx.save(); ctx.translate(p.x, p.y); ctx.rotate(node.yaw * Math.PI / 180)
        ctx.fillStyle = palette.productCore; ctx.strokeStyle = palette.productCasing; ctx.lineWidth = 1
        ctx.fillRect(-scale * .25, -scale * .4, scale * .5, scale * .8); ctx.strokeRect(-scale * .25, -scale * .4, scale * .5, scale * .8)
        ctx.restore()
      }
    }
    for (const b of area.buildings) {
      const p = project(b.position.x, b.position.y)
      const frame = spriteFrame(b.modelKey)
      if (layers.buildings) {
        // 屏幕 Y 向下，建筑和偏离原点的模型图都随正 yaw 顺时针旋转。
        ctx.save()
        let custom = false
        try {
          ctx.translate(p.x, p.y)
          ctx.scale(b.eastScale, 1)
          ctx.rotate(b.yaw * Math.PI / 180)
          if (options.drawBuilding) {
            ctx.save()
            try { custom = options.drawBuilding(ctx, b, scale) } finally { ctx.restore() }
          }
          if (!custom && atlas && frame) {
            const [sx, sy, w, h, offsetX, offsetY, gridW, gridH] = frame
            ctx.drawImage(atlas, sx, sy, w, h, offsetX * scale, offsetY * scale, gridW * scale, gridH * scale)
          } else if (!custom) {
            ctx.fillStyle = palette.unknownFill; ctx.fillRect(-scale * .45, -scale * .6, scale * .9, scale * 1.2)
          }
        } finally { ctx.restore() }
        if (!frame && !custom && scale >= 9) {
          tag(ctx, p.x + 3, p.y, `#${b.itemId}`, palette.unknownTagBg, palette.unknownTagBorder, palette.unknownTagText, box, fonts)
        }
      }
      if (layers.footprints) {
        ctx.fillStyle = palette.footprintFill; ctx.strokeStyle = palette.footprintStroke; ctx.lineWidth = .8
        for (const polygon of b.polygons) {
          ctx.beginPath()
          for (let i = 0; i < polygon.length; i += 2) {
            const pt = project(polygon[i], polygon[i + 1])
            if (!i) ctx.moveTo(pt.x, pt.y); else ctx.lineTo(pt.x, pt.y)
          }
          ctx.closePath(); ctx.fill(); ctx.stroke()
        }
      }
      if (layers.product && b.highlighted) {
        ctx.fillStyle = palette.productDiamondFill; ctx.strokeStyle = palette.productDiamondStroke; ctx.lineWidth = 1.1
        const s = Math.max(2, Math.min(7, scale * .42))
        ctx.beginPath(); ctx.moveTo(p.x, p.y - s); ctx.lineTo(p.x + s, p.y); ctx.lineTo(p.x, p.y + s); ctx.lineTo(p.x - s, p.y)
        ctx.closePath(); ctx.fill(); ctx.stroke()
      }
      if (layers.directions && layers.buildings) {
        const angle = b.yaw * Math.PI / 180, dx = b.eastScale * Math.sin(angle), dy = -Math.cos(angle)
        const size = Math.max(4, Math.min(16, scale * 1.2))
        ctx.beginPath(); ctx.moveTo(p.x, p.y); ctx.lineTo(p.x + size * dx, p.y + size * dy)
        arrow(ctx, p.x + size * dx, p.y + size * dy, dx, dy, size * .4)
        ctx.strokeStyle = palette.directionArrow; ctx.lineWidth = 1.5; ctx.stroke()
      }
    }
    if (layers.stations) for (const b of area.buildings) {
      if (b.stationNumber === undefined) continue
      const p = project(b.position.x, b.position.y)
      ctx.beginPath(); ctx.arc(p.x, p.y, Math.max(3, scale * 2.8), 0, Math.PI * 2)
      ctx.strokeStyle = palette.stationRing; ctx.lineWidth = 2; ctx.stroke()
      tag(ctx, p.x + scale * 2, p.y - scale * 2.8, `塔 ${b.stationNumber}`, palette.stationTagBg, palette.stationTagBorder, palette.stationTagText, box, fonts)
    }
    const hole = area.emptyRects[0]
    if (layers.emptyRects && hole) {
      const a = project(hole.x, hole.y + hole.height)
      tag(ctx, a.x + 3, a.y + 3, `最大空框 ${hole.width} × ${hole.height} 格`, palette.emptyTagBg, palette.emptyTagBorder, palette.emptyTagText, box, fonts)
    }
    for (const overlay of options.overlays ?? []) {
      ctx.save()
      try { overlay.draw(ctx, area, scene, project, scale) } finally { ctx.restore() }
    }
  } finally { ctx.restore() }

  // 外框细线与工程四角定位标放在最上层，保持清晰边界
  if (plateW > 4 && plateH > 4) {
    ctx.save()
    ctx.strokeStyle = palette.mapFrame
    ctx.lineWidth = 1
    ctx.strokeRect(origin.x + 0.5, origin.y + 0.5, plateW - 1, plateH - 1)
    drawRegistrationTicks(ctx, origin.x, origin.y, plateW, plateH, 7, palette.mapTickAccent)
    ctx.restore()
  }
}

/** 绘制底部图形化图例（实际几何色标 + 说明文字，替代纯文字描述）。 */
function drawLegendBar(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  maxWidth: number,
  layers: typeof defaultFloorplanLayers,
  scene: FloorplanScene,
  palette: FloorplanPalette,
  fonts: ChartFonts,
) {
  type Swatch = 'empty' | 'station' | 'product' | 'direction'
  const items: {swatch: Swatch; label: string}[] = []
  const spaceLabel = scene.occupancy === 'production' ? '无生产设备或物流塔' : '无已识别固定建筑'
  if (layers.emptyRects) items.push({swatch: 'empty', label: spaceLabel})
  if (layers.stations) items.push({swatch: 'station', label: '物流塔'})
  if (layers.product && scene.product) items.push({swatch: 'product', label: `${scene.product.name}出料`})
  if (layers.directions) items.push({swatch: 'direction', label: '建筑朝向与物流方向'})
  if (!items.length) return

  ctx.save()
  ctx.font = `400 11px ${fonts.ui}`
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'left'
  let cursor = x
  const limit = x + maxWidth

  for (const item of items) {
    const labelW = ctx.measureText(item.label).width
    const swatchW = item.swatch === 'product' || item.swatch === 'direction' ? 16 : 11
    const needW = swatchW + 6 + labelW
    if (cursor + needW > limit && cursor > x) break

    if (item.swatch === 'empty') {
      ctx.fillStyle = palette.emptyFillMain
      ctx.fillRect(cursor, y - 5, 10, 10)
      ctx.strokeStyle = palette.emptyStrokeMain
      ctx.lineWidth = 1.2
      ctx.strokeRect(cursor + 0.5, y - 4.5, 9, 9)
    } else if (item.swatch === 'station') {
      ctx.beginPath()
      ctx.arc(cursor + 5, y, 4.5, 0, Math.PI * 2)
      ctx.strokeStyle = palette.stationRing
      ctx.lineWidth = 1.8
      ctx.stroke()
    } else if (item.swatch === 'product') {
      ctx.beginPath(); ctx.moveTo(cursor, y); ctx.lineTo(cursor + 15, y)
      ctx.strokeStyle = palette.productCasing; ctx.lineWidth = 4; ctx.stroke()
      ctx.beginPath(); ctx.moveTo(cursor + 1, y); ctx.lineTo(cursor + 14, y)
      ctx.strokeStyle = palette.productCore; ctx.lineWidth = 1.5; ctx.stroke()
    } else {
      ctx.beginPath(); ctx.moveTo(cursor, y); ctx.lineTo(cursor + 14, y)
      arrow(ctx, cursor + 14, y, 1, 0, 4.5)
      ctx.strokeStyle = palette.directionArrow; ctx.lineWidth = 1.4; ctx.stroke()
    }

    ctx.fillStyle = palette.textSecondary
    ctx.fillText(item.label, cursor + swatchW + 6, y + 0.5)
    cursor += needW + 18
  }
  ctx.restore()
}

/** 将一个分析结果绘成新 Canvas。多 Area 使用各自局部坐标，同一份场景可反复切换图层与日夜主题。 */
export async function renderFloorplan(scene: FloorplanScene, options: RenderOptions = {}): Promise<HTMLCanvasElement> {
  const areas = options.areaIndex === undefined ? scene.areas : scene.areas.filter(a => a.index === options.areaIndex)
  if (!areas.length && options.areaIndex !== undefined) throw new Error(`蓝图中没有 Area ${options.areaIndex}`)
  const palette = resolveFloorplanPalette(options.theme ?? 'light')
  const width = options.width ?? 1440
  const inventory = options.buildingList ? summarizeBuildingInventory(areas) : undefined
  const panel = inventory && inventoryPanelSize(width, inventory, areas, scene.product?.id)
  const panelGap = 16
  const rightMargin = 16
  const mapWidth = panel ? width - panel.width - panelGap - rightMargin : width
  const columns = Math.max(1, Math.min(Math.floor(mapWidth / 320) || 1, Math.ceil(Math.sqrt(areas.length))))
  const rows = Math.max(1, Math.ceil(areas.length / columns))
  const natural = areas.length === 1
    ? mapWidth * Math.max(1, areas[0].bounds.height) / Math.max(1, areas[0].bounds.width)
    : rows * mapWidth / columns * .72
  const headerBottom = 68
  const stageTop = 78
  const footerHeight = 32
  const height = options.height ?? Math.min(4096, Math.max(360, Math.round(natural + 126), Math.ceil((panel?.height ?? 0) + stageTop + footerHeight)))
  if (![width, height].every(n => Number.isSafeInteger(n) && n >= 240 && n <= 8192) || width * height > 32 * 1024 * 1024) {
    throw new Error('图表边长须在 240 到 8192 像素之间，总面积上限为 32 兆像素')
  }
  const layers = {...defaultFloorplanLayers, ...options.layers}
  const [fonts, atlas, itemIcons] = await Promise.all([
    ensureChartFonts(),
    (layers.buildings || inventory) && areas.some(a => a.buildings.length) ? loadAtlas() : Promise.resolve(undefined),
    inventory ? loadItemIcons() : Promise.resolve(undefined),
  ])

  const canvas = document.createElement('canvas')
  canvas.width = width; canvas.height = height
  canvas.setAttribute('role', 'img')
  const title = options.title ?? scene.title
  canvas.setAttribute('aria-label', `${title}俯视图，${scene.stats.entities} 个实体` + (inventory ? `，附 ${inventory.rows.length} 种建筑清单` : ''))
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('当前环境无法创建 Canvas 2D 上下文')

  // 图纸底色与顶栏标题区
  ctx.fillStyle = palette.sheetBg
  ctx.fillRect(0, 0, width, height)

  ctx.textBaseline = 'alphabetic'
  ctx.textAlign = 'left'
  ctx.font = `700 21px ${fonts.ui}`
  ctx.fillStyle = palette.textPrimary
  ctx.fillText(title, 18, 32, width - 36)

  const {product, stats} = scene
  const subtitle: string[] = []
  if (product?.baseProductionPerMinute != null) {
    subtitle.push(`${product.name}基础满载 ${Number(product.baseProductionPerMinute.toFixed(2))} 个/分`)
  }
  if (areas.length === 1) subtitle.push(`${areas[0].width} × ${areas[0].height} 格`)
  subtitle.push(`全图 ${stats.stations} 座物流塔`, `${stats.machines} 台生产设备`)
  ctx.font = `400 12.5px ${fonts.ui}`
  ctx.fillStyle = palette.textSecondary
  ctx.fillText(subtitle.join('   ·   '), 18, 54, width - 36)

  // 顶栏分割细线
  ctx.fillStyle = palette.headerDivider
  ctx.fillRect(16, headerBottom, width - 32, 1)

  // 左侧俯视图分区绘制
  const cellWidth = mapWidth / columns
  const cellHeight = (height - stageTop - footerHeight) / rows
  if (cellWidth < 64 || cellHeight < 56) throw new Error('分区数量超出此画布可读范围，请增大画布或指定 areaIndex')
  areas.forEach((area, i) => {
    const left = i % columns * cellWidth
    const top = stageTop + Math.floor(i / columns) * cellHeight
    const labelHeight = scene.areas.length > 1 ? 20 : 0
    if (labelHeight) {
      ctx.textBaseline = 'alphabetic'
      ctx.textAlign = 'left'
      ctx.fillStyle = palette.textSecondary
      ctx.font = `600 11.5px ${fonts.display}`
      ctx.fillText(`Area ${area.index}  ·  ${area.width} × ${area.height} 格`, left + 18, top + 12)
    }
    drawArea(
      ctx, area, scene,
      {x: left + 38, y: top + labelHeight, width: cellWidth - 50, height: cellHeight - labelHeight - 20},
      options, layers, palette, fonts, atlas,
    )
  })

  // 右侧蓝图工程分析面板
  if (inventory && panel) {
    drawInventoryPanel(
      ctx,
      inventory,
      {x: width - panel.width - rightMargin, y: stageTop, width: panel.width, height: height - stageTop - footerHeight},
      {
        scene,
        areas,
        scope: options.areaIndex === undefined ? '全图' : `Area ${options.areaIndex}`,
        isFullScene: options.areaIndex === undefined,
      },
      palette,
      fonts,
      atlas,
      itemIcons,
    )
  }

  // 底部图形化图例
  drawLegendBar(ctx, 18, height - 15, mapWidth - 32, layers, scene, palette, fonts)
  return canvas
}
