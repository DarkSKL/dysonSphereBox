// 说明：条件集按“块间且、块内或”投影；旧草稿使用分配律等价展开。
// 边界：超过引擎条数上限的旧草稿保留原式，只允许清空后重新编辑。
import type {RuleDraft, RuleDraftLeaf, RuleDraftNode} from '../../types/seed'
import {isRuleDraftGroup} from './seed-presentation'

export function ruleRows(draft: RuleDraft, maxLeaves: number): RuleDraftLeaf[][] | null {
  let rows: RuleDraftLeaf[][] = []
  for (const child of draft.conditions) {
    const childRows = isRuleDraftGroup(child) ? ruleRows(child, maxLeaves) : [[child]]
    if (!childRows) return null
    if (childRows.length === 0) continue
    if (draft.combine === 'And' || rows.length === 0) {
      rows = [...rows, ...childRows]
    } else {
      rows = rows.flatMap((left) => childRows.map((right) => [...left, ...right]))
    }
    if (rows.reduce((total, row) => total + row.length, 0) > maxLeaves) return null
  }
  return rows
}

export function draftFromRuleRows(rows: RuleDraftLeaf[][]): RuleDraft {
  const conditions = rows.map((row): RuleDraftNode => row.length === 1 ? row[0] : {combine: 'Or', conditions: row})
  return {combine: 'And', conditions}
}
