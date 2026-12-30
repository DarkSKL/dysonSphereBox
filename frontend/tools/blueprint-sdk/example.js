import {connectBuilder} from './builder-client.js'

// 这个宿主页只通过公开接口访问编辑器。更换 iframe 来源时请同时配置编辑器允许的父页来源。
const el = (id) => document.getElementById(id)
const frame = el('editor')
const controls = el('controls')
const switches = document.querySelectorAll('[data-key]')
const select = el('station')
const slot = el('slot')
const limit = el('limit')
const practice = el('practice')
const trySorter = new URLSearchParams(location.search).get('example') === 'sorter'
let api,
  items,
  project,
  active,
  currentTool,
  stamp = 0,
  refreshing = false,
  again = false,
  drag
function notify(text, error = false) {
  el('log').textContent = text
  el('log').classList.toggle('error', error)
}
function report(error) {
  notify(error.message || String(error), true)
  if (error.code === 'CONFLICT') refresh()
}
function on(id, event, run) {
  el(id).addEventListener(event, async (e) => {
    try {
      await run(e)
    } catch (error) {
      report(error)
    }
  })
}
on('toggle', 'click', () => {
  controls.hidden = !controls.hidden
  el('toggle').textContent = controls.hidden ? '展开控制台' : '收起控制台'
  el('toggle').setAttribute('aria-expanded', String(!controls.hidden))
  document.body.style.gridTemplateColumns = controls.hidden ? '100%' : ''
  document.body.style.gridTemplateRows = controls.hidden ? 'auto minmax(0,1fr)' : ''
})
function populate(element, rows, preferred) {
  const key = JSON.stringify(rows)
  if (element.dataset.rows !== key) {
    element.replaceChildren(...rows.map(([value, text]) => new Option(text, String(value))))
    element.dataset.rows = key
  }
  if (rows.some(([id]) => String(id) === String(preferred))) element.value = String(preferred)
}
function updateLimit() {
  const cargo = active?.storage[+slot.value]
  if (!cargo) return
  limit.max = Math.max(active.capacity, cargo.max)
  limit.value = cargo.max
  el('amount').textContent = limit.value + ' / ' + limit.max
}
function showStation(n, preferred) {
  active = n
  if (currentTool) showTool(currentTool)
  const rows = n?.storage.flatMap((s, i) => (s ? [[i, i + 1 + ' · ' + (items.get(s.itemId) ?? s.itemId)]] : [])) ?? []
  populate(slot, rows, preferred)
  el('ports').disabled = el('inspect').disabled = select.disabled = !n
  el('empty').hidden = !!rows.length
  el('empty').textContent = n ? '在编辑器内点击空栏位选择货物。' : '在编辑器里放置物流站即可调节货物上限。'
  el('slot-settings').hidden = !rows.length
  el('live').checked = !!n?.reading
  el('source').hidden = !n?.reading
  if (!rows.length) return
  el('charge').textContent = '充能 ' + (n.chargePower / 1e6).toFixed(1) + ' MW'
  el('stack').textContent = '集装 ' + n.effectiveStack + ' 层'
  if (!drag) updateLimit()
}
function showSettings(options) {
  for (const control of switches) control.checked = options[control.dataset.key]
}
function showProject(state) {
  project = state
  el('name').textContent = state.name
  el('count').textContent = state.count + ' 个对象'
  el('undo').disabled = !state.canUndo
  el('redo').disabled = !state.canRedo
  el('export').disabled = !state.count
}
async function selectStation(id, preferred = 1) {
  const current = ++stamp
  if (!id) {
    showStation(null, 0)
    return
  }
  const n = await api.call('station.get', {id})
  if (current === stamp) showStation(n, preferred)
}
async function refresh() {
  if (refreshing) {
    again = true
    return
  }
  refreshing = true
  try {
    do {
      again = false
      const snapshot = await api.call('editor.state')
      showProject(snapshot)
      const rows = []
      for (const item of [2103, 2104]) {
        let offset = 0
        do {
          const page = await api.call('entity.list', {item, offset, limit: 500})
          for (const n of page.rows) rows.push([n.id, n.name + ' #' + n.id])
          offset += page.rows.length
          if (!page.rows.length || offset >= page.total) break
        } while (true)
      }
      if (again) continue
      const id = snapshot.ui.inspector
      const preferred = rows.some(([key]) => key === id) ? id : +select.value
      populate(select, rows, preferred)
      await selectStation(+select.value, +select.value === active?.id ? +slot.value : 1)
    } while (again)
  } catch (error) {
    report(error)
  } finally {
    refreshing = false
    if (again) void refresh()
  }
}
async function inspect(stationTab = 'settings') {
  if (!active) return
  const id = active.id
  await api.call('view.focus', {ids: [id], instant: true})
  await api.call('ui.open', {panel: 'entity', id, stationTab})
}
// A、B 始终指点击顺序。取放角色随 R 反转，独立于示例里具体的建筑和镜头。
function showTool(tool) {
  currentTool = tool
  const {item, sorter} = tool
  practice.hidden = !sorter && !(trySorter && !active)
  el('station-controls').hidden = !active && !practice.hidden
  if (practice.hidden) return
  const {phase, first, target, reversed, filter, reason} = sorter ?? {}
  const describe = (pin) =>
    !pin ? '未选择' : pin.slot < 0 ? '传送带 #' + pin.id : '建筑 #' + pin.id + ' · ' + (pin.slot + 1) + ' 号口'
  const b = first && target?.id !== first.id ? target : undefined
  practice.dataset.phase = phase ?? 'free'
  el('take-sorter').hidden = !!sorter
  el('sorter-name').textContent = sorter ? items.get(item) : '分拣器'
  el('role-a').textContent = reversed ? 'A　卸货' : 'A　取货'
  el('role-b').textContent = reversed ? 'B　取货' : 'B　卸货'
  el('pin-a').textContent = describe(first ?? target)
  el('pin-a').dataset.role = first ? 'first' : ''
  el('pin-b').textContent = describe(b)
  el('pin-b').dataset.role = phase === 'ready' ? 'second' : ''
  const hint = {
    free: '指向建筑边缘的白色槽位或传送带，点击确定起点。',
    aim: first ? '点击改用 ' + (target?.slot + 1) + ' 号口。' : '金色标记是当前落点，点击或按住拖动。',
    locked: '起点已锁定。指向浅绿色圆点可预览另一端。',
    ready: '点击完成接驳' + (filter ? '，仅取' + (items.get(filter) ?? filter) : '') + '。',
    blocked: reason,
  }
  el('instruction').textContent = hint[phase] || '拿起分拣器后，指向建筑边缘或传送带。'
}
async function createExample() {
  await api.call('project.new', {example: 'station'})
  const state = await api.call('station.update', {
    id: 2,
    patch: {
      storage: [
        {slot: 0, local: 'supply', max: 5000},
        {slot: 1, local: 'supply', max: 1400},
      ],
    },
  })
  showStation(state, 1)
  await inspect()
  await refresh()
  notify('拖动仓储上限，或在画布里直接修改物流站。')
}
async function download(game) {
  const blob = game
    ? new Blob([await api.call('blueprint.export')], {type: 'text/plain;charset=utf-8'})
    : await api.call('project.file')
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob)
  link.download =
    project.name.replace(/[\\/:*?"<>|]/g, '_') +
    (game ? '.txt' : '.dsbox.json' + (blob.type === 'application/gzip' ? '.gz' : ''))
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 60000)
  notify(game ? '已生成整张游戏蓝图。' : '已导出包含规划与显示设置的工程。')
}
async function start() {
  api = await connectBuilder(frame)
  el('connection').textContent = '已连接 · v' + api.version + ' · ' + api.commands.length + ' 个接口'
  el('connection').classList.add('connected')
  items = new Map((await api.call('catalog.items')).map((row) => [row.id, row.name]))
  showSettings(await api.call('settings.get'))
  if (trySorter) {
    await api.call('project.new', {example: 'sorter'})
    await refresh()
    el('sorter').textContent = '重新练习 ↗'
    notify('已拿起极速分拣器。试着把量子化工厂接到传送带。')
  } else await createExample()
  api.on('tool', showTool)
  showTool(await api.call('tool.get'))
  api.on('settings', showSettings)
  api.on('change', (event) => {
    showProject(event)
    notify((event.undo ? '已撤销 · ' : '') + event.label)
    // 仅换图、批量变更或增删物流站时重新分页。调整充能、仓容和货物时只重读当前站。
    const hub = (item) => item === 2103 || item === 2104
    if (!event.affected || event.affected.some(({from, to}) => from !== to && (hub(from) || hub(to)))) {
      void refresh()
    } else if (!event.displayOnly && active && event.affected.some(({id}) => id === active.id)) {
      void selectStation(active.id, +slot.value).catch(report)
    }
  })
  api.on('panel', (panel) => {
    if (
      panel.inspector &&
      panel.inspector !== active?.id &&
      [...select.options].some((o) => +o.value === panel.inspector)
    ) {
      select.value = String(panel.inspector)
      selectStation(panel.inspector).catch(report)
    }
  })
  api.on('telemetry', ({id, reading}) => {
    if (id !== active?.id) return
    el('live').checked = !!reading
    el('source').hidden = !reading
  })
  for (const control of switches)
    control.onchange = () => api.call('settings.set', {[control.dataset.key]: control.checked}).catch(report)
  controls.inert = false
  controls.setAttribute('aria-busy', 'false')
  window.addEventListener('pagehide', () => api.close(), {once: true})
}
on('take-sorter', 'click', async () => {
  await api.call('tool.set', {mode: 'build', item: 2013})
  frame.contentWindow.focus()
})
on('inspect', 'click', () => inspect())
on('ports', 'click', () => inspect('ports'))
on('cover', 'click', () => api.call('ui.open', {panel: 'file', tab: 'cover'}))
on('station', 'change', async () => {
  await selectStation(+select.value)
  await inspect()
})
on('slot', 'change', updateLimit)
on('limit', 'input', () => {
  drag ??= {id: active.id, slot: +slot.value, revision: project.revision}
  el('amount').textContent = limit.value + ' / ' + limit.max
})
on('limit', 'pointercancel', () => {
  drag = undefined
  updateLimit()
})
on('limit', 'change', async () => {
  const {id, slot: index, revision} = drag ?? {id: active.id, slot: +slot.value, revision: project.revision}
  drag = undefined
  try {
    await api.call('station.update', {id, patch: {storage: [{slot: index, max: +limit.value}]}}, {ifRevision: revision})
  } finally {
    await refresh()
  }
})
on('live', 'change', async () => {
  const reading = el('live').checked
    ? {
        energy: 132000000,
        capacity: 240000000,
        powered: true,
        storage: active.storage.flatMap((s, i) =>
          s
            ? [
                {
                  slot: i,
                  itemId: s.itemId,
                  current: Math.round(s.max * 0.62),
                  transit: Math.round(s.max * (i % 2 ? -0.14 : 0.16)),
                },
              ]
            : [],
        ),
      }
    : null
  await api.call('station.telemetry', {id: active.id, reading}, {ifRevision: project.revision})
  notify(reading ? '已接入宿主生成的演示读数。' : '已清除演示读数。')
})
on('open', 'click', () => el('file').click())
on('file', 'change', async (e) => {
  const file = e.target.files[0]
  e.target.value = ''
  if (file) await api.call('project.open', {data: file})
})
on('undo', 'click', () => api.call('history.undo'))
on('redo', 'click', () => api.call('history.redo'))
on('export', 'click', () => download(true))
on('save', 'click', () => download(false))
on('settings', 'click', () => api.call('ui.open', {panel: 'options'}))
for (const key of ['globe', 'focus'])
  on(key, 'click', async () => {
    await api.call('ui.open', {panel: 'none'})
    await api.call('view.' + key, key === 'focus' ? {ids: []} : undefined)
  })
start().catch((error) => {
  el('connection').textContent = '连接失败'
  el('connection').classList.add('error')
  report(error)
})
