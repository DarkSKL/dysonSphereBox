import {spriteFrame} from './sprites'
import {summarizeBuildingInventory} from './inventory'
import {drawInventoryPanel, inventoryPanelSize} from './inventory-panel'
import type {ChartSegment, FloorplanArea, FloorplanLayer, FloorplanScene, GridRect, RenderOptions} from './types'

// 图集保留零度朝向及每个模型相对于真实建筑原点的偏移（包括不对称模型）。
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
const font = '"Microsoft YaHei", system-ui, sans-serif'
// 从低到高绘制，交叠处由高架带覆盖地面带；列分别对应三个带速等级。
const beltColors = [
  ['#a5b7ac', '#85aaa0', '#8eafbd'],
  ['#889f92', '#69998c', '#7098ab'],
  ['#6e897a', '#528677', '#527e94'],
]
const heightBand = (height: number) => height < .45 ? 0 : height < 2.4 ? 1 : 2
const armColors = ['#af9a74', '#a49a76', '#998f7c', '#937da3']
export const defaultFloorplanLayers: Readonly<Record<FloorplanLayer, boolean>> = Object.freeze({
  grid: true, emptyRects: true, belts: true, sorters: true, buildings: true, stations: true,
  footprints: false, product: true, directions: false,
})
type Project = (x: number, y: number) => {x: number; y: number}

function arrow(ctx: CanvasRenderingContext2D, x: number, y: number, dx: number, dy: number, size: number) {
  const length = Math.hypot(dx, dy)
  if (length < 1e-6) return
  const u = dx / length * size, v = dy / length * size
  ctx.moveTo(x - u - .55*v, y - v + .55*u)
  ctx.lineTo(x, y)
  ctx.lineTo(x - u + .55*v, y - v - .55*u)
}

function links(ctx: CanvasRenderingContext2D, rows: readonly ChartSegment[], project: Project,
               accept: (s: ChartSegment) => boolean, color: string, width: number, arrows: boolean) {
  ctx.beginPath()
  for (const seg of rows) {
    if (!accept(seg)) continue
    const a = project(seg.from.x, seg.from.y), b = project(seg.to.x, seg.to.y)
    const dx = b.x-a.x, dy = b.y-a.y
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
    if (Math.hypot(dx, dy) < .1) {
      // 竖直升降的带段或零跨度分拣器在俯视投影中是一个点。
      ctx.moveTo(a.x-.55, a.y); ctx.lineTo(a.x+.55, a.y)
    } else if (arrows) {
      arrow(ctx, a.x + .72*dx, a.y + .72*dy, dx, dy, Math.min(3.7, Math.hypot(dx,dy)*.36))
    }
  }
  ctx.strokeStyle = color; ctx.lineWidth = width; ctx.stroke()
}

function tag(ctx: CanvasRenderingContext2D, x: number, y: number, label: string, color: string, box: GridRect) {
  ctx.font = `600 11px ${font}`
  const width = ctx.measureText(label).width + 8
  x = Math.max(box.x, Math.min(box.x + box.width - width, x))
  y = Math.max(box.y, Math.min(box.y + box.height - 16, y))
  ctx.fillStyle = color; ctx.fillRect(x, y, width, 16)
  ctx.fillStyle = '#fff'; ctx.fillText(label, x + 4, y + 12)
}

function gridLines(ctx: CanvasRenderingContext2D, box: GridRect, area: FloorplanArea, scale: number, project: Project) {
  const target = 52 / scale, base = 10 ** Math.floor(Math.log10(target))
  const step = Math.max(1, ([1,2,5,10].find(v => v*base >= target) ?? 10)*base)
  ctx.font = `11px ${font}`; ctx.fillStyle = '#536e79'; ctx.strokeStyle = '#d8e5e6'; ctx.lineWidth = 1
  ctx.beginPath()
  for (let x = 0; x <= area.width; x += step) {
    const a = project(x, 0), b = project(x, area.height)
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
    ctx.fillText(String(x), a.x-3, Math.min(box.y+box.height+14, a.y+14))
  }
  for (let y = 0; y <= area.height; y += step) {
    const a = project(0, y), b = project(area.width, y)
    ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y)
    ctx.fillText(String(y), a.x-ctx.measureText(String(y)).width-5, a.y+3)
  }
  ctx.stroke()
}

function drawArea(ctx: CanvasRenderingContext2D, area: FloorplanArea, scene: FloorplanScene, box: GridRect,
                  options: RenderOptions, layers: typeof defaultFloorplanLayers, atlas?: HTMLImageElement) {
  const bounds = area.bounds
  const scale = Math.min(box.width / Math.max(1,bounds.width), box.height / Math.max(1,bounds.height))
  const left = box.x + (box.width-bounds.width*scale)/2 - bounds.x*scale
  const bottom = box.y + (box.height+bounds.height*scale)/2 + bounds.y*scale
  const project: Project = (x,y) => ({x: left+x*scale, y: bottom-y*scale})
  const origin = project(0, area.height)
  ctx.fillStyle = '#fcfdfd'; ctx.fillRect(origin.x, origin.y, area.width*scale, area.height*scale)
  if (layers.grid) gridLines(ctx, box, area, scale, project)
  ctx.save()
  try {
    ctx.beginPath(); ctx.rect(box.x, box.y, box.width, box.height); ctx.clip()
    if (layers.emptyRects) {
      for (const [index,r] of area.emptyRects.entries()) {
        const a = project(r.x, r.y+r.height)
        ctx.fillStyle = index ? '#24987913' : '#24987929'
        ctx.fillRect(a.x, a.y, r.width*scale, r.height*scale)
        ctx.strokeStyle = index ? '#62a899' : '#197361'; ctx.lineWidth = index ? 1 : 1.8
        ctx.setLineDash(index ? [4,3] : []); ctx.strokeRect(a.x, a.y, r.width*scale, r.height*scale)
      }
      ctx.setLineDash([])
    }
    const beltWidth = Math.max(1, Math.min(5, scale*.25))
    if (layers.belts) {
      for (const [height, colors] of beltColors.entries()) {
        for (const [lv, color] of colors.entries()) {
          links(ctx, area.belts, project, s => s.itemId === 2001+lv && heightBand(Math.max(s.from.z,s.to.z)) === height,
            color, beltWidth, layers.directions)
        }
      }
      for (const node of area.isolatedBelts) {
        const p = project(node.position.x, node.position.y), angle = node.yaw*Math.PI/180
        ctx.save(); ctx.translate(p.x,p.y); ctx.rotate(angle)
        ctx.fillStyle = beltColors[heightBand(node.position.z)][node.itemId-2001]
        ctx.fillRect(-scale*.28,-scale*.44,scale*.56,scale*.88)
        if (layers.directions) {
          ctx.beginPath(); arrow(ctx,0,-scale*.22,0,-1,scale*.35)
          ctx.strokeStyle = '#203f50'; ctx.lineWidth = 1; ctx.stroke()
        }
        ctx.restore()
      }
      for (const link of area.transfers) {
        const p = project(link.position.x, link.position.y)
        ctx.fillStyle = '#2a788b'; ctx.beginPath(); ctx.arc(p.x,p.y,3,0,Math.PI*2); ctx.fill()
        tag(ctx,p.x+4,p.y-14,`↔ ${link.otherArea}`,'#376a78',box)
      }
    }
    if (layers.sorters) {
      for (let lv = 0; lv < armColors.length; lv++) {
        links(ctx, area.sorters, project, s => s.itemId === 2011+lv, armColors[lv], Math.max(1,beltWidth*.58),
          layers.directions || scale >= 10)
      }
    }
    if (layers.product && scene.product) {
      links(ctx, area.belts, project, s => s.highlighted, '#195674', beltWidth+2, false)
      links(ctx, area.belts, project, s => s.highlighted, '#fff', Math.max(.8,beltWidth*.52), layers.directions)
      links(ctx, area.sorters, project, s => s.highlighted, '#305e4d', Math.max(1,beltWidth*.8), true)
      for (const node of area.isolatedBelts) {
        if (!node.highlighted) continue
        const p = project(node.position.x, node.position.y)
        ctx.save(); ctx.translate(p.x,p.y); ctx.rotate(node.yaw*Math.PI/180)
        ctx.fillStyle = '#fff'; ctx.strokeStyle = '#195674'; ctx.lineWidth = 1
        ctx.fillRect(-scale*.25,-scale*.4,scale*.5,scale*.8); ctx.strokeRect(-scale*.25,-scale*.4,scale*.5,scale*.8)
        ctx.restore()
      }
    }
    for (const b of area.buildings) {
      const p = project(b.position.x,b.position.y)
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
            const [sx,sy,w,h,offsetX,offsetY,gridW,gridH] = frame
            ctx.drawImage(atlas,sx,sy,w,h,offsetX*scale,offsetY*scale,gridW*scale,gridH*scale)
          } else if (!custom) {
            ctx.fillStyle = '#606d80'; ctx.fillRect(-scale*.45,-scale*.6,scale*.9,scale*1.2)
          }
        } finally { ctx.restore() }
        if (!frame && !custom && scale >= 9) tag(ctx,p.x+3,p.y,`#${b.itemId}`,'#536174',box)
      }
      if (layers.footprints) {
        ctx.fillStyle = '#6e69ab35'; ctx.strokeStyle = '#625d9b'; ctx.lineWidth = .8
        for (const polygon of b.polygons) {
          ctx.beginPath()
          for (let i = 0; i < polygon.length; i+=2) {
            const pt = project(polygon[i],polygon[i+1])
            if (!i) ctx.moveTo(pt.x,pt.y); else ctx.lineTo(pt.x,pt.y)
          }
          ctx.closePath(); ctx.fill(); ctx.stroke()
        }
      }
      if (layers.product && b.highlighted) {
        ctx.fillStyle = '#fff'; ctx.strokeStyle = '#325d6d'; ctx.lineWidth = 1
        const s = Math.max(2,Math.min(7,scale*.42))
        ctx.beginPath(); ctx.moveTo(p.x,p.y-s); ctx.lineTo(p.x+s,p.y); ctx.lineTo(p.x,p.y+s); ctx.lineTo(p.x-s,p.y)
        ctx.closePath(); ctx.fill(); ctx.stroke()
      }
      if (layers.directions && layers.buildings) {
        const angle = b.yaw*Math.PI/180, dx = b.eastScale*Math.sin(angle), dy = -Math.cos(angle)
        const size = Math.max(4, Math.min(16, scale*1.2))
        ctx.beginPath(); ctx.moveTo(p.x,p.y); ctx.lineTo(p.x+size*dx,p.y+size*dy)
        arrow(ctx,p.x+size*dx,p.y+size*dy,dx,dy,size*.4)
        ctx.strokeStyle = '#273f52'; ctx.lineWidth = 1.5; ctx.stroke()
      }
    }
    if (layers.stations) for (const b of area.buildings) {
      if (b.stationNumber === undefined) continue
      const p = project(b.position.x,b.position.y)
      ctx.beginPath(); ctx.arc(p.x,p.y,Math.max(3,scale*2.8),0,Math.PI*2)
      ctx.strokeStyle = '#ac6637'; ctx.lineWidth = 2; ctx.stroke()
      tag(ctx,p.x+scale*2,p.y-scale*2.8,`塔 ${b.stationNumber}`,'#815335',box)
    }
    const hole = area.emptyRects[0]
    if (layers.emptyRects && hole) {
      const a = project(hole.x,hole.y+hole.height)
      tag(ctx,a.x+2,a.y+2,`最大空框 ${hole.width} × ${hole.height} 格`,'#236b5b',box)
    }
    for (const overlay of options.overlays ?? []) {
      ctx.save()
      try { overlay.draw(ctx,area,scene,project,scale) } finally { ctx.restore() }
    }
  } finally { ctx.restore() }
}

/** 将一个分析结果绘成新 Canvas。多 Area 使用各自局部坐标，同一份场景可反复切换图层。 */
export async function renderFloorplan(scene: FloorplanScene, options: RenderOptions = {}): Promise<HTMLCanvasElement> {
  const areas = options.areaIndex === undefined ? scene.areas : scene.areas.filter(a => a.index === options.areaIndex)
  if (!areas.length && options.areaIndex !== undefined) throw new Error(`蓝图中没有 Area ${options.areaIndex}`)
  const width = options.width ?? 1440
  const inventory = options.buildingList ? summarizeBuildingInventory(areas) : undefined
  const panel = inventory && inventoryPanelSize(width, inventory)
  const mapWidth = panel ? width - panel.width - 16 : width
  const columns = Math.max(1, Math.min(Math.floor(mapWidth/320) || 1, Math.ceil(Math.sqrt(areas.length))))
  const rows = Math.max(1,Math.ceil(areas.length/columns))
  const natural = areas.length === 1 ? mapWidth*Math.max(1,areas[0].bounds.height)/Math.max(1,areas[0].bounds.width) : rows*mapWidth/columns*.72
  const height = options.height ?? Math.min(4096, Math.max(320, Math.round(natural + 120), Math.ceil((panel?.height ?? 0) + 100)))
  if (![width,height].every(n => Number.isSafeInteger(n) && n >= 240 && n <= 8192) || width*height > 32*1024*1024) {
    throw new Error('图表边长须在 240 到 8192 像素之间，总面积上限为 32 兆像素')
  }
  const layers = {...defaultFloorplanLayers, ...options.layers}
  const atlas = (layers.buildings || inventory) && areas.some(a => a.buildings.length) ? await loadAtlas() : undefined
  const canvas = document.createElement('canvas')
  canvas.width = width; canvas.height = height
  canvas.setAttribute('role','img')
  const title = options.title ?? scene.title
  canvas.setAttribute('aria-label',`${title}俯视图，${scene.stats.entities} 个实体` + (inventory ? `，附 ${inventory.rows.length} 种建筑清单` : ''))
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('当前环境无法创建 Canvas 2D 上下文')
  ctx.fillStyle = '#ecf2f2'; ctx.fillRect(0,0,width,height)
  ctx.font = `bold 22px ${font}`; ctx.fillStyle = '#163944'; ctx.fillText(title,16,32,width-32)
  const {product,stats} = scene
  const subtitle = []
  if (product?.baseProductionPerMinute != null) subtitle.push(`${product.name}基础满载 ${Number(product.baseProductionPerMinute.toFixed(2))} 个/分`)
  if (areas.length === 1) subtitle.push(`${areas[0].width} × ${areas[0].height} 格`)
  subtitle.push(`全图 ${stats.stations} 座物流塔`, `${stats.machines} 台生产设备`)
  ctx.font = `14px ${font}`; ctx.fillStyle = '#456570'; ctx.fillText(subtitle.join('  ·  '),16,55,width-32)
  const cellWidth = mapWidth/columns, cellHeight = (height-94)/rows
  if (cellWidth < 64 || cellHeight < 56) throw new Error('分区数量超出此画布可读范围，请增大画布或指定 areaIndex')
  areas.forEach((area,i) => {
    const left = i%columns*cellWidth, top = 70+Math.floor(i/columns)*cellHeight
    const labelHeight = scene.areas.length > 1 ? 19 : 0
    if (labelHeight) {
      ctx.fillStyle = '#315260'; ctx.font = `bold 12px ${font}`
      ctx.fillText(`Area ${area.index} · ${area.width} × ${area.height} 格`,left+16,top+12)
    }
    drawArea(ctx,area,scene,{x:left+38,y:top+labelHeight,width:cellWidth-52,height:cellHeight-labelHeight-20},options,layers,atlas)
  })
  if (inventory && panel) {
    drawInventoryPanel(ctx,inventory,{x:width-panel.width-12,y:70,width:panel.width,height:height-100},
      options.areaIndex === undefined ? '全图' : `Area ${options.areaIndex}`,atlas)
  }
  const spaceLabel = scene.occupancy === 'production' ? '无生产设备或物流塔' : '无已识别固定建筑'
  const legend = [layers.emptyRects && `青色框  ${spaceLabel}`, layers.stations && '橙色圆环  物流塔',
    layers.product && product && `白色描边  ${product.name}出料`, layers.directions && '箭头  建筑朝向与物流方向'].filter(Boolean)
  ctx.font = `12px ${font}`; ctx.fillStyle = '#456570'; ctx.fillText(legend.join('     '),16,height-9,mapWidth-32)
  return canvas
}
