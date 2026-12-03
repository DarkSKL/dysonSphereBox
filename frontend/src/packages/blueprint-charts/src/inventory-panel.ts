import {resolveModelKey} from '../../algorithm-viz/src/catalog'
import {spriteFrame} from './sprites'
import type {BuildingInventory, BuildingInventoryRow, GridRect} from './types'

const designWidth = 440
const rowHeight = 27
const numbers = new Intl.NumberFormat('zh-CN', {maximumFractionDigits: 2})
const face = '"Microsoft YaHei", system-ui, sans-serif'

function watts(value: number): string {
  for (const [unit, size] of [['GW',1e9],['MW',1e6],['kW',1e3]] as const) {
    if (value >= size) return numbers.format(value/size) + ' ' + unit
  }
  return numbers.format(value) + ' W'
}

function measured(value: number, missing: number, format: (n: number) => string): string {
  if (!missing) return format(value)
  return value > 0 ? '≥' + format(value) : '未知'
}

function powerText(row: BuildingInventoryRow, generation: boolean): string {
  const transfer = generation ? row.dischargeWatts : row.chargeWatts
  if (transfer) return (generation ? '放 ' : '充 ') + watts(transfer)
  if (!generation && row.selfPoweredWatts) return '自供 ' + watts(row.selfPoweredWatts)
  const value = generation ? row.generationWatts : row.demandWatts
  return measured(value, row.missingPower, n => n ? watts(n) : '—')
}

function notesFor(inventory: BuildingInventory) {
  const notes = ['占地按各类型投影计格，合计已去除重叠。', '功率为基础额定值，物流塔采用蓝图充能上限。']
  if (inventory.rows.some(r => r.chargeWatts || r.dischargeWatts || r.selfPoweredWatts)) {
    notes.push('充放电上限与自供功率单列，不计入电网合计。')
  }
  if (inventory.rows.some(r => r.missingFootprints || r.missingPower)) notes.push('未知表示缺少原型，≥ 为已知部分。')
  return notes
}

function designHeight(inventory: BuildingInventory) {
  return 65 + Math.max(1, inventory.rows.length)*rowHeight + 38 + 15*notesFor(inventory).length
}

/** 为右栏保留画布内的空间，自动高度容纳全部行；显式尺寸下表格等比适配。 */
export function inventoryPanelSize(width: number, inventory: BuildingInventory) {
  const panelWidth = Math.min(width*.43, Math.max(330,width*.36))
  return {width: panelWidth, height: designHeight(inventory)*panelWidth/designWidth}
}

function drawIcon(ctx: CanvasRenderingContext2D, atlas: HTMLImageElement | undefined, itemId: number, y: number) {
  const frame = spriteFrame(resolveModelKey(itemId))
  if (atlas && frame) {
    const [x,top,w,h] = frame, scale = 18/Math.max(w,h)
    ctx.drawImage(atlas,x,top,w,h,21-w*scale/2,y-h*scale/2,w*scale,h*scale)
    return
  }
  ctx.strokeStyle = itemId >= 2011 && itemId <= 2014 ? '#947856' : '#628a9b'
  ctx.lineWidth = 2
  ctx.beginPath(); ctx.moveTo(13,y+2); ctx.lineTo(28,y-2)
  ctx.lineTo(24,y-4); ctx.stroke()
}

export function drawInventoryPanel(ctx: CanvasRenderingContext2D, inventory: BuildingInventory, box: GridRect,
                                   scope: string, atlas?: HTMLImageElement) {
  const height = designHeight(inventory)
  const scale = Math.min(box.width/designWidth, box.height/height)
  ctx.save()
  try {
    ctx.translate(box.x+box.width-designWidth*scale, box.y)
    ctx.scale(scale,scale)
    ctx.fillStyle = '#fbfdfc'; ctx.fillRect(0,0,designWidth,height)
    ctx.strokeStyle = '#c4d3d4'; ctx.lineWidth = 1; ctx.strokeRect(.5,.5,designWidth-1,height-1)
    ctx.textBaseline = 'middle'; ctx.textAlign = 'left'; ctx.fillStyle = '#193b45'; ctx.font = `bold 18px ${face}`
    ctx.fillText('建筑清单',12,20)
    ctx.textAlign = 'right'; ctx.fillStyle = '#516b73'; ctx.font = `12px ${face}`
    ctx.fillText(`${scope} · ${inventory.rows.length} 种`,428,20)
    ctx.fillStyle = '#e5eeee'; ctx.fillRect(1,39,designWidth-2,24)
    const columns = [175,243,332,428]
    ctx.fillStyle = '#385760'; ctx.textAlign = 'left'; ctx.fillText('建筑类型',12,51)
    ctx.textAlign = 'right'
    const headings = ['数量','占地 / 格²','额定发电','额定耗电']
    headings.forEach((title,i) => ctx.fillText(title,columns[i],51))
    let y = 64, count = 0, generation = 0, demand = 0, missingPower = 0, missingFootprints = 0
    for (const [i,row] of inventory.rows.entries()) {
      const mid = y + rowHeight/2
      if (i%2 === 1) { ctx.fillStyle = '#f1f5f4'; ctx.fillRect(1,y,designWidth-2,rowHeight) }
      drawIcon(ctx,atlas,row.itemId,mid)
      ctx.fillStyle = '#294550'; ctx.textAlign = 'left'; ctx.font = `13.5px ${face}`
      ctx.fillText(row.name,35,mid,94)
      ctx.textAlign = 'right'
      ctx.fillText(numbers.format(row.count),columns[0],mid,43)
      ctx.fillText(measured(row.footprintGrid2,row.missingFootprints,numbers.format),columns[1],mid,64)
      ctx.fillStyle = row.generationWatts || row.dischargeWatts ? '#246b56' : '#60747b'
      ctx.fillText(powerText(row,true),columns[2],mid,83)
      ctx.fillStyle = row.demandWatts || row.chargeWatts || row.selfPoweredWatts ? '#795133' : '#60747b'
      ctx.fillText(powerText(row,false),columns[3],mid,93)
      count += row.count; generation += row.generationWatts; demand += row.demandWatts
      missingPower += row.missingPower; missingFootprints += row.missingFootprints; y += rowHeight
    }
    if (!inventory.rows.length) {
      ctx.textAlign = 'left'; ctx.fillStyle = '#60747b'; ctx.fillText('该选区没有建筑',12,y+rowHeight/2); y += rowHeight
    }
    ctx.fillStyle = '#dce9e6'; ctx.fillRect(1,y,designWidth-2,28)
    ctx.textAlign = 'left'; ctx.fillStyle = '#234c43'; ctx.font = `bold 13.5px ${face}`; ctx.fillText('合计',12,y+14)
    ctx.textAlign = 'right'
    const totals = [numbers.format(count),measured(inventory.footprintGrid2,missingFootprints,numbers.format),
      measured(generation,missingPower,watts),measured(demand,missingPower,watts)]
    totals.forEach((text,i) => ctx.fillText(text,columns[i],y+14,[48,65,85,94][i]))
    ctx.textAlign = 'left'; ctx.fillStyle = '#52686e'; ctx.font = `11px ${face}`; y += 42
    for (const note of notesFor(inventory)) { ctx.fillText(note,12,y,416); y += 15 }
  } finally { ctx.restore() }
}
