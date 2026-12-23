import type {EncyclopediaAchievement, EncyclopediaAchievementGroup} from '../../types/encyclopedia'
import achievements from './achievements.json'

// =============== 成就阅读分组 ===============
// 说明：分组只用于图鉴筛选，黑雾模式要求由成就各自的达成条件决定。
export const encyclopediaAchievementGroups: readonly {key: EncyclopediaAchievementGroup; label: string}[] = [
  {key: 'gathering', label: '采集与开局'},
  {key: 'construction', label: '建造与物流'},
  {key: 'icarus', label: '伊卡洛斯'},
  {key: 'exploration', label: '星际探索'},
  {key: 'production', label: '生产规模'},
  {key: 'power', label: '电力与戴森球'},
  {key: 'challenge', label: '通关挑战'},
  {key: 'combat', label: '黑雾战斗'},
]

// =============== 原版成就索引 ===============
// 说明：scripts/encyclopedia/achievements.py 校验分组和关联键，按原版编号生成中文条目。
// 边界：仅展示离线数据，不读取平台或存档的解锁进度。
export const encyclopediaAchievements: readonly EncyclopediaAchievement[] = achievements as EncyclopediaAchievement[]
