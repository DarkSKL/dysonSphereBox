import type {EncyclopediaEntry, EncyclopediaRelation, EncyclopediaResearch} from '../../../types/encyclopedia'

// =============== 科技等级与整级消耗 ===============
// 说明：等级是游戏中的实际级数，同一科技的相邻原型可以拥有不同的系数和效果。
export function researchLevel(research: EncyclopediaResearch, requested?: number): number {
  return requested !== undefined && Number.isSafeInteger(requested)
    ? Math.min(research.maxLevel, Math.max(research.level, requested))
    : research.level
}

/** 对应游戏 TechProto.GetHashNeeded，系数可为负，不能将等级换算为从零开始的偏移量。 */
export function researchHash(research: EncyclopediaResearch, requested?: number): number {
  const level = researchLevel(research, requested)
  return research.hashBase + level * research.hashCoef1 + level * level * research.hashCoef2
}

/** 原版矩阵整级消耗均可整除。先用大整数计算乘积，避免高等级中间结果超出安全整数。 */
function scaleIngredient(relation: EncyclopediaRelation, hash: number, initialHash: number): EncyclopediaRelation {
  if (relation.type !== 'ingredient' || relation.quantity === undefined) return relation
  const amount = BigInt(relation.quantity) * BigInt(hash) / BigInt(initialHash)
  return {...relation, quantity: Number(amount)}
}

/** 仅替换升级名称的等级后缀，保留游戏译名以及普通科技名称中的数字。 */
export function researchName(entry: EncyclopediaEntry, level: number): EncyclopediaEntry['name'] {
  const base = (name: string) => name.replace(/\s+(?:\d+(?:–\d+)? 级|\(Lv\d+(?:–\d+)?\))$/, '')
  return {
    zh: `${base(entry.name.zh)} ${level} 级`,
    ...(entry.name.en ? {en: `${base(entry.name.en)} (Lv${level})`} : {}),
  }
}

/** 为详情创建只读投影，原型、关联条目和搜索索引始终保留起始级数据。 */
export function atResearchLevel(entry: EncyclopediaEntry, requested?: number): EncyclopediaEntry {
  const research = entry.research
  if (!research || research.level === research.maxLevel) return entry
  const level = researchLevel(research, requested)
  const initialHash = researchHash(research)
  const hash = researchHash(research, level)
  // 段内升级只需上一级。跨段及隐性前置只在本段首级展示，沿用原型给出的等级。
  const relations = entry.relations
    .filter(relation => level === research.level || (relation.type !== 'prerequisite' && relation.type !== 'implicitPrerequisite'))
    .map(relation => scaleIngredient(relation, hash, initialHash))
  if (level > research.level) relations.push({type: 'prerequisite', target: `technology:${entry.id}`, level: level - 1})
  return {
    ...entry,
    name: researchName(entry, level),
    properties: entry.properties.map(property => property.label === '研究哈希' ? {...property, value: hash} : property),
    relations,
  }
}
