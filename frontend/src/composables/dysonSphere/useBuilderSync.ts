import {computed, ref, type ShallowRef} from 'vue'
import type {BuilderCodec} from '../../pages/services/dysonSphere/builder-codec'
import {exportGame} from '../../packages/blueprint-builder/game'
import type {Workshop} from '../../packages/blueprint-builder/store'
import {fileSyncMode, selectBlueprintFile, type BlueprintFile} from '../../services/blueprint-sync-file'

// =============== 建造页整图同步 ===============
// 本机自动存档、手动生成的选区码和游戏文件分开维护。只对当前工程的已提交改动计数，
// 编码、磁盘写入串行；读写期间若继续编辑，只提交仍然有效的结果。
type SyncPhase = 'idle' | 'choosing' | 'confirm' | 'linked' | 'pending' | 'writing' | 'saved' | 'blocked' | 'error'
interface Session {
  target: BlueprintFile
  project: Workshop
  accepted: boolean
  revision: number
  saved: number
  createdAt?: string
  writing?: Promise<void>
}

const captions: Record<SyncPhase, string> = {
  idle: '自动同步整图',
  choosing: '选择文件中',
  confirm: '已有游戏蓝图',
  linked: '已连接',
  pending: '等待同步',
  writing: '同步中',
  saved: '已同步',
  blocked: '暂未同步',
  error: '同步已暂停',
}

function reason(error: unknown): string {
  if (error instanceof DOMException) {
    if (error.name === 'NotFoundError') return '文件已移走或删除，请重新选择'
    if (error.name === 'NotAllowedError' || error.name === 'SecurityError')
      return '没有文件写入权限，请重新授权或手动导出'
    if (error.name === 'NoModificationAllowedError') return '文件正被其他窗口占用，请稍后重试'
  }
  return error instanceof Error ? error.message : String(error)
}

export function useBuilderSync(
  work: ShallowRef<Workshop>,
  codec: BuilderCodec,
  message: (s: string, error?: boolean) => void,
) {
  const mode = fileSyncMode(codec)
  const phase = ref<SyncPhase>('idle')
  const path = ref('')
  const savedAt = ref('')
  const problem = ref('')
  const caption = computed(() => captions[phase.value])
  const hint = computed(() => {
    if (problem.value) return problem.value
    if (phase.value === 'confirm') return '打开已有文件继续编辑，或用当前整图覆盖'
    if (path.value) return path.value
    if (mode === 'download') return '此浏览器不支持持续写入。可手动导出，或用盒子、Chrome、Edge 打开'
    return '选定游戏蓝图目录内的 .txt，编辑后自动更新。切换工程时停止'
  })
  let session: Session | undefined
  let timer = 0
  let generation = 0
  function fail(e: unknown, state: 'error' | 'blocked'): void {
    phase.value = state
    problem.value = reason(e)
    message(problem.value, true)
  }
  async function submit(s: Session): Promise<void> {
    const revision = s.revision
    const current = () => session === s && work.value === s.project && revision === s.revision
    if (!current()) return
    phase.value = 'writing'
    problem.value = ''
    let code: string
    try {
      if (!s.project.nodes.size) throw Error('空工程不会覆盖游戏蓝图。放置建筑后继续同步')
      const data = exportGame(s.project.design())
      // 新工程原本在每次导出时生成时间。会话内保持同一创建时间，撤销回原样时可省掉重复落盘。
      s.createdAt ??= data.createdAt
      data.createdAt = s.createdAt
      code = await codec.encode(data)
      if (!code.startsWith('BLUEPRINT:')) throw Error('游戏码无效，已保留上次的文件')
    } catch (e) {
      if (current()) fail(e, 'blocked')
      return
    }
    if (!current()) return
    try {
      await s.target.write(code, current)
    } catch (e) {
      // 文件冲突属于整个会话。就算错误到达前又改过工程，也不能继续覆盖。
      if (session === s) {
        cancel()
        fail(e, 'error')
      }
      return
    }
    if (!current()) return
    s.saved = revision
    savedAt.value = new Date().toLocaleTimeString('zh-CN', {hour12: false})
    phase.value = 'saved'
  }
  async function flush(): Promise<void> {
    const s = session
    if (!s?.accepted || phase.value === 'blocked' || phase.value === 'error') return
    cancel()
    // 保证切图、隐藏页面、立即同步与自动触发共用同一条写入队列。
    while (session === s && work.value === s.project && s.revision !== s.saved) {
      if (s.writing) await s.writing
      else {
        s.writing = submit(s).finally(() => {
          s.writing = undefined
        })
        await s.writing
      }
      if (phase.value !== 'pending') return
      // 写入中发生的连续改动仍由最后一次编辑的定时器合并。
      if (timer) return
    }
  }
  function now(): Promise<void> {
    if (!session) return Promise.resolve()
    session.accepted = true
    session.target.original = ''
    session.revision++
    phase.value = 'pending'
    problem.value = ''
    cancel()
    return flush()
  }
  function cancel(): void {
    window.clearTimeout(timer)
    timer = 0
  }
  function changed(): void {
    if (!session?.accepted || phase.value === 'error') return
    session.revision++
    phase.value = 'pending'
    problem.value = ''
    window.clearTimeout(timer)
    timer = window.setTimeout(() => {
      timer = 0
      void flush()
    }, 750)
  }
  async function stop(): Promise<void> {
    generation++
    cancel()
    const old = session
    session = undefined
    phase.value = 'idle'
    path.value = savedAt.value = problem.value = ''
    if (!old) return
    await old.writing
    await old.target.close().catch(() => undefined)
  }
  async function select(): Promise<void> {
    if (session || phase.value === 'choosing') return
    const id = ++generation
    const project = work.value
    phase.value = 'choosing'
    problem.value = ''
    try {
      const target = await selectBlueprintFile(project.name, codec)
      if (id !== generation || work.value !== project) {
        await target?.close()
        return
      }
      if (!target) {
        phase.value = 'idle'
        return
      }
      session = {target, project, accepted: false, revision: 0, saved: 0}
      path.value = target.path
      if (target.original) phase.value = 'confirm'
      else await now()
    } catch (e) {
      if (id !== generation) return
      if (e instanceof DOMException && e.name === 'AbortError') phase.value = 'idle'
      else fail(e, 'error')
    }
  }
  // 用原文件自身建立工程时不立即反向覆盖。只有玩家提交新改动后才触发首次同步。
  function original(): string | undefined {
    return phase.value === 'confirm' ? session?.target.original : undefined
  }
  function attach(): void {
    if (!session || !session.target.original) return
    session.target.original = ''
    session.project = work.value
    session.accepted = true
    phase.value = 'linked'
  }
  async function finish(discard = false): Promise<string> {
    if (!discard) await flush()
    const warning =
      !discard && session?.accepted && session.revision !== session.saved
        ? problem.value || '上一张蓝图还有未写入的改动'
        : ''
    await stop()
    return warning
  }
  const pending = () => phase.value === 'pending' || phase.value === 'writing'
  return {
    mode,
    phase,
    path,
    savedAt,
    problem,
    caption,
    hint,
    pending,
    original,
    attach,
    select,
    now,
    changed,
    flush,
    stop,
    finish,
  }
}
