import {computed, ref, watch} from 'vue'
import type {LibraryState, Summary} from '../../services/theme/theme-repository'

// =============== 主题库筛选和勾选 ===============
// 选择只对当前可见结果生效。同名作品按编号区分，版本变化、切换账号或退出管理后不能沿用旧勾选。
export type WorkPrompt =
  | {kind: 'delete'; entries: {work: Summary; current: boolean; draftUpdated: number}[]}
  | {kind: 'create' | 'copy' | 'rename'; work?: Summary}
  | {kind: 'background'; work: Summary; choices: {label: string; value: string}[]; warning: string; initial: string}

export function useThemeSelection(state: () => LibraryState | undefined) {
  const works = computed(() => state()?.works ?? [])
  const drafts = computed(() => new Map(state()?.drafts?.map(d => [d.id, d.updated])))
  const query = ref('')
  const filtered = computed(() => works.value.filter(w => w.name.toLowerCase().includes(query.value.trim().toLowerCase())))
  const managing = ref(false)
  const selected = ref(new Set<string>())
  const checked = computed(() => filtered.value.filter(w => selected.value.has(w.id)))
  const all = computed(() => !!filtered.value.length && checked.value.length === filtered.value.length)
  function toggle(item: Summary) {
    if (selected.value.has(item.id)) selected.value.delete(item.id)
    else selected.value.add(item.id)
  }
  function toggleAll() {
    selected.value = new Set(all.value ? [] : filtered.value.map(w => w.id))
  }
  function stopManaging() {
    managing.value = false
    selected.value.clear()
  }
  function deletion(items: Summary[]): WorkPrompt {
    return {kind:'delete', entries:items.map(work => ({
      work, current:work.id === state()?.applied?.id, draftUpdated:drafts.value.get(work.id) ?? 0,
    }))}
  }
  watch(query, () => selected.value.clear(), {flush:'sync'})
  watch(() => state()?.session, () => { stopManaging(); query.value = '' })
  watch(() => state()?.online, online => { if (!online) stopManaging() })
  watch(works, (list, prior) => {
    if (!list.length) { stopManaging(); query.value = ''; return }
    if (!selected.value.size) return
    const existing = new Map(prior.map(w => [w.id,w.revision]))
    selected.value = new Set(list.filter(w => selected.value.has(w.id) && existing.get(w.id) === w.revision).map(w => w.id))
  })
  return {works, drafts, query, filtered, managing, selected, checked, all, toggle, toggleAll, stopManaging, deletion}
}
