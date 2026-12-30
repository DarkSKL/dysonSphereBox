import {changeMetadata} from '../cover'
import {examples} from '../examples'
import {bool, fields, integer, oneOf} from '../input'
import {inspectionSteps} from '../inspection'
import {projectBlob, projectText} from '../project-file'
import {buildHandlers} from './build'
import {
  checkRevision,
  dimensions,
  failure,
  panel,
  project,
  syncInfo,
  targets,
  textField,
  toolInfo,
  type Handlers,
  type Workspace,
} from './context'
import type {Example} from './contract'
import {entityHandlers} from './entities'
import {viewHandlers} from './view'

// =============== 工程与宿主命令 ===============
async function readData(data: string | Blob) {
  return data instanceof Blob ? projectText(data) : textField(data, 256 * 1024 * 1024)
}

export function createHandlers(state: Workspace, alive: () => boolean): Handlers {
  const {work, file, ui, edit, hud} = state
  const {transfer} = file
  const getState = () => project(state)
  const selected = () => [...hud.selected]
  const sync = () => syncInfo(state)
  return {
    ...buildHandlers(state),
    ...entityHandlers(state),
    ...viewHandlers(state),
    'editor.state': () => ({
      ...getState(),
      isolated: ui.isolated,
      selected: selected(),
      camera: {...edit.value!.rig.current},
      tool: toolInfo(state),
      ui: panel(state),
      sync: sync(),
      ...dimensions(state),
      performance: {...ui.fps},
    }),
    async 'project.new'(req) {
      fields(req, 'example')
      const key = req.example === undefined ? 'new' : oneOf(req.example, Object.keys(examples) as Example[])
      await transfer.create(key)
      return getState()
    },
    async 'project.open'(req) {
      fields(req, 'data')
      const revision = ui.revision
      const text = await readData(req.data)
      if (!alive()) throw failure('DISPOSED', '建造工作区已关闭')
      checkRevision(state, revision)
      await transfer.open(text)
      return getState()
    },
    async 'project.validate'(req) {
      fields(req, 'data')
      const {draft, game} = await transfer.decode(await readData(req.data))
      const {name, description, entities} = draft
      return {name, description, count: entities.length, game}
    },
    'project.set'(req) {
      fields(req, 'name description cover')
      if (req.name !== undefined) textField(req.name, 100)
      if (req.description !== undefined) textField(req.description, 1000)
      changeMetadata(work.value, req)
      return getState()
    },
    'project.export': () => JSON.stringify(transfer.snapshot()),
    'project.file': () => projectBlob(transfer.snapshot()),
    async 'project.save'() {
      await transfer.save()
      return getState()
    },
    'blueprint.export'(req) {
      fields(req, 'selection')
      return transfer.encode(req.selection === undefined ? false : bool(req.selection))
    },
    'history.undo'() {
      state.command('undo')
      return getState()
    },
    'history.redo'() {
      state.command('redo')
      return getState()
    },
    'selection.get': selected,
    'selection.set'(req) {
      fields(req, 'ids inspect')
      const ids = targets(state, req.ids, true).map((n) => n.id)
      const inspect = req.inspect === undefined ? false : bool(req.inspect)
      if (!inspect) state.inspect()
      edit.value!.select(ids, inspect)
      return selected()
    },
    'tool.get': () => toolInfo(state),
    'stats.production'() {
      const {draw, supply, idle, research, producers, researchers, unset, balance} = state.ledger.value
      return {draw, supply, idle, research, producers, researchers, unset, balance: [...balance.values()]}
    },
    async 'stats.inspect'(req) {
      fields(req, 'limit')
      const revision = ui.revision
      const steps = inspectionSteps(work.value, req.limit === undefined ? 500 : integer(req.limit, 1, 5000))
      // 保持与面板相同的分帧预算。长图检查期间用户仍能编辑，但旧检查不能覆盖新结论。
      for (;;) {
        if (!alive()) throw failure('DISPOSED', '建造工作区已关闭')
        checkRevision(state, revision)
        const until = performance.now() + 5
        do {
          const step = steps.next()
          if (step.done) return step.value
        } while (performance.now() < until)
        await new Promise<void>((resolve) => window.setTimeout(resolve, 0))
      }
    },
    'sync.status': sync,
    async 'sync.flush'() {
      // 只刷新用户已明确绑定的文件，不触发选择、确认、覆盖或重试。
      await file.sync.flush()
      return sync()
    },
  }
}
