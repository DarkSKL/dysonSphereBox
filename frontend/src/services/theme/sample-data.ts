import type {ForumPostSummary} from '../../types/forum'
import type {ResourceSummary, ResourceType} from '../../types/market'

// =============== 只读示例 ===============
// 演示实体只用于本地展示组件，字段按实际页面契约检查。不带作者头像、远程封面或任何业务凭据。
export const resourceRows = {
  模组: ['建设辅助', '物流统计', '背包整理', '配方查询', '星图导航', '蓝图工具'],
  蓝图: ['电磁矩阵生产线', '自动化基地', '极地科研站', '小型物流站'],
  存档: ['初始星系', '蓝巨星基地', '银河工业区'],
  机甲: ['晨曦', '远航者', '星云'],
  球壳: ['赤道环带', '恒星之冠', '轨道观测站'],
}
export type ResourceTab = keyof typeof resourceRows
export const mods = [
  ['建设辅助', '快速定位常用设施'], ['蓝图工具', '整理和查阅本地蓝图'], ['星图导航', '浏览星系与航线'],
  ['物流统计', '查看各项生产数据'], ['背包整理', '批量整理常用物品'], ['配方查询', '检索相关的生产配方'],
  ['建筑清单', '汇总建筑用量'], ['生产线管理', '分组查看各个工厂'],
]

const topics = [
  ['物流站蓝图怎么规划？', '分享一份适合起步阶段的星际物流布局。', '蓝图交流'],
  ['初到银河', '从第一块铁矿到自动化基地，记录这次开局。', '萌新问答'],
  ['我的极地科研站', '利用极地留白连接研究站和物流站。', '基地展示'],
  ['恒星边的能源网络', '一起看看太阳帆和戴森壳的发电情况。', '交流'],
  ['蓝图工具箱', '常用组件的收纳和命名。', '蓝图交流'],
  ['一条新的星际航线', '怎么让两颗行星之间的运输更稳定？', '萌新问答'],
]
const names = ['观测员', '星际工程师', '晨星', '天琴座']
const time = (i: number) => new Date(Date.UTC(2026, 5, 18, 9, 48 - i * 7)).toISOString()
export const posts: ForumPostSummary[] = topics.map(([title, excerpt, name], i) => ({
  id:i+1, title, excerpt, category:{id:i+1, code:'sample', name, sort:i, enabled:true}, isFeatured:i === 0,
  authorId:i+1, authorName:names[i % names.length], createdAt:time(i),
  viewCount:140 + i*27, likeCount:23 + i, favoriteCount:12 + i, replyCount:4 + i, liked:false, favorited:false,
}))

const kinds: Record<ResourceTab, ResourceType> = {模组:'mod', 蓝图:'blueprint', 存档:'save', 机甲:'mecha', 球壳:'shell'}
const featured: [ResourceTab, string, string][] = [
  ['蓝图','物流站蓝图','对称布局，适合布置在赤道附近。'], ['存档','极地科研站','自动化研究与物流系统。'],
  ['球壳','赤道环带','环绕恒星的第一层结构。'], ['模组','背包整理','整理常用材料和建筑。'],
  ['机甲','远航者','来自深空的配色。'], ['蓝图','冶炼基地','模块化铁块生产线。'],
]
export const market: ResourceSummary[] = featured.map(([kind,title,summary],i) => ({
  id:i+1, title, summary, resourceType:kinds[kind], source:'upload', state:'visible',
  categoryId:i+1, categoryName:kind, modCategoryIds:[], modCategoryNames:[], tags:[], versionNumber:1, versionLabel:'1.0',
  fileName:'', fileSize:8192 * (i+1), sha256:'', hasCover:false, coverVersion:'',
  downloadCount:136 + i * 52, likeCount:14 + i, ratingAvg:4.5, ratingCount:i+2, likedByMe:false, isOwner:false,
  author:{id:i+1, username:'', nickName:names[i % names.length], avatar:''}, createdAt:time(i), updatedAt:time(i),
}))
