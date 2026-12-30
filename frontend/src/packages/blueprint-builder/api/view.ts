import {isStation} from '../catalog'
import {bool, fields, numberIn, oneOf} from '../input'
import {snap, world} from '../planet'
import {at, coordinate, dimensions, panel, target, targets, type Handlers, type Workspace} from './context'

export function viewHandlers(
  state: Workspace,
): Pick<
  Handlers,
  | 'view.get'
  | 'view.set'
  | 'view.focus'
  | 'view.globe'
  | 'view.settle'
  | 'view.capture'
  | 'grid.snap'
  | 'grid.fromDegrees'
  | 'grid.pick'
  | 'grid.project'
  | 'ui.open'
  | 'settings.get'
  | 'settings.set'
> {
  const {ui, hud, options, edit} = state
  const instant = (value?: boolean) => (value === undefined ? !options.uiAnimations : bool(value))
  function finishView() {
    const e = edit.value!
    hud.camera = {...e.rig.current}
    e.scene.refresh()
    return {...e.rig.goal}
  }
  return {
    'view.get': () => ({...edit.value!.rig.current}),
    'view.set'(req) {
      fields(req, 'camera instant')
      const limits = {
        x: [-500, 500],
        y: [-250, 250],
        elevation: [0, 60],
        azimuth: [-360, 360],
        pitch: [9, 90],
        distance: [4.2, 1050],
      } as const
      fields(req.camera, Object.keys(limits).join(' '))
      for (const key of Object.keys(req.camera) as (keyof typeof limits)[]) {
        const [min, max] = limits[key]
        numberIn(req.camera[key], min, max)
      }
      edit.value!.rig.set(req.camera, instant(req.instant))
      return finishView()
    },
    'view.focus'(req) {
      fields(req, 'ids instant')
      const e = edit.value!
      e.focus(req.ids === undefined ? e.selection : targets(state, req.ids, true), instant(req.instant))
      return finishView()
    },
    'view.globe'(req) {
      fields(req, 'instant')
      const now = instant(req.instant)
      const rig = edit.value!.rig
      rig.overview()
      if (now) rig.set({}, true)
      return finishView()
    },
    async 'view.settle'(req) {
      fields(req, 'timeout')
      const {scene, rig} = edit.value!
      await scene.settle(req.timeout === undefined ? undefined : numberIn(req.timeout, 1, 120000))
      return {...rig.current}
    },
    async 'view.capture'() {
      const {scene} = edit.value!
      await scene.settle()
      return scene.capture()
    },
    'grid.snap': (p) => coordinate(snap(at(p))),
    'grid.fromDegrees'(req) {
      fields(req, 'longitude latitude h snap')
      const site = at({
        x: numberIn(req.longitude, -180, 180) / 0.36,
        y: numberIn(req.latitude, -90, 90) / 0.36,
        h: req.h,
      })
      return coordinate(req.snap === undefined || bool(req.snap) ? snap(site) : site)
    },
    'grid.project': (p) => edit.value!.rig.screen(world(at(p))),
    'grid.pick'(req) {
      fields(req, 'x y h snap')
      const {width, height} = dimensions(state)
      const {rig} = edit.value!
      const ray = rig.ray(numberIn(req.x, 0, width), numberIn(req.y, 0, height))
      const p = rig.ground(ray, req.h === undefined ? 0 : numberIn(req.h, 0, 40))
      const align = req.snap === undefined || bool(req.snap)
      return p ? coordinate(align ? snap(p) : p) : null
    },
    'settings.get': () => ({...options}),
    'settings.set'(req) {
      fields(req, Object.keys(options).join(' '))
      for (const [key, value] of Object.entries(req)) {
        if (key === 'quality') oneOf(value, ['auto', 'high', 'fast'])
        else if (['pan', 'zoom', 'orbit'].includes(key)) numberIn(value, 0.2, 3)
        else bool(value)
      }
      Object.assign(options, req)
      return {...options}
    },
    'ui.open'(req) {
      if (req.panel === 'entity') {
        fields(req, 'panel id stationTab inventory')
        const n = target(state, req.id)
        if (req.stationTab !== undefined) {
          if (!isStation(n)) throw Error('请选择物流运输站')
          oneOf(req.stationTab, ['ports', 'settings'])
        }
        if (req.inventory !== undefined) bool(req.inventory)
        edit.value!.select([n.id], true)
        if (req.stationTab !== undefined) ui.stationTab = req.stationTab
        if (req.inventory !== undefined) ui.packOpen = req.inventory
      } else if (req.panel === 'file') {
        fields(req, 'panel tab')
        ui.tabKey = req.tab === undefined ? 'open' : oneOf(req.tab, ['open', 'cover', 'local', 'import', 'export'])
        state.open('file')
      } else if (req.panel === 'stats') {
        fields(req, 'panel tab')
        const tab = req.tab === undefined ? 'all' : oneOf(req.tab, ['all', 'io', 'items', 'power', 'audit'])
        state.open('stats')
        ui.tab = tab
      } else {
        fields(req, 'panel')
        state.open(oneOf(req.panel, ['options', 'help', 'planet', 'inventory', 'find', 'none']))
      }
      return panel(state)
    },
  }
}
