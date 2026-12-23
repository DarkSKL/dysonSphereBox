import type {EncyclopediaAchievement, EncyclopediaAchievementGroup} from '../../types/encyclopedia'
import achievementsData from './achievements.json'

// =============== 成就索引 ===============
// 说明：128 个 Steam 成就，名称与达成条件对照游戏内成就列表，编号与顺序参考 BWIKI「成就」页；
//       提示为本模块编写的简要说明，分组为本模块的阅读归类，不代表游戏内分类。数据位于 achievements.json，供前端与后端 MCP 共用。
// 边界：不读取 Steam 或存档进度；关联条目只引用已收录的实体 key，构建期由 catalog 校验。
export const encyclopediaAchievementGroups = achievementsData.groups as unknown as readonly {key: EncyclopediaAchievementGroup; label: string}[]
export const encyclopediaAchievements = achievementsData.items as unknown as readonly EncyclopediaAchievement[]
