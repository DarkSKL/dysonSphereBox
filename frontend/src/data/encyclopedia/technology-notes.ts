import notesData from './technology-notes.json'

// =============== 科技离线说明 ===============
// 按 FactorioLab 实体 ID 维护，独立于 import-data.mjs 生成的分片。第一句说明用途，第二句说明研究带来的变化。
// 参考本地配方关系和戴森球计划 BWIKI「科技」「升级」。多级研究按 ID 末尾的等级取值，不能依赖分片顺序。数据位于 technology-notes.json，供前端与后端 MCP 共用。
type TechnologyNote = readonly [description: string, effect: string]
type UpgradeNote = readonly [description: string, effects: string | readonly string[]]
const notes = notesData as unknown as { research: Record<string, TechnologyNote>; upgrades: Record<string, UpgradeNote> }
const research = notes.research
const upgrades = notes.upgrades

/** 优先匹配独立科技（包括带数字后缀的科技），未收录的新等级不套用相邻等级的效果。 */
export function technologyNote(id: string): TechnologyNote | undefined {
  if (research[id]) return research[id]
  const match = /^(.+)-(\d+)$/.exec(id)
  const series = match && upgrades[match[1]]
  if (!series) return undefined
  const [description, effects] = series
  const effect = typeof effects === 'string' ? effects : effects[Number(match[2]) - 1]
  return effect ? [description, effect] : undefined
}
