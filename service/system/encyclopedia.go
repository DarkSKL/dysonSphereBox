package system

// 文件职责：暴露离线游戏图鉴与成就查询业务契约，供 MCP 工具调用。
// 使用：service/agent 工具 Handler 调用；边界：只读静态嵌入数据，不访问数据库、网络或游戏文件。

import encyclopediaHelper "DysonSphereBox/helper/encyclopedia"

// SearchEncyclopedia 职责：按关键词、类别与标签检索图鉴条目摘要。
// 使用：MCP 工具 search_encyclopedia；边界：只返回摘要，单次最多 50 条。
// @MCP:tool
// @MCP:name search_encyclopedia
// @MCP:group encyclopedia
// @MCP:description 检索离线游戏图鉴条目（建筑、物品、配方、科技、资源），返回摘要与总数。游戏参数需要数字 ID 时优先复用已核实的 gameId，缺失时先搜索并核对类别，禁止猜测或拼接
// @MCP:displayName 搜索游戏图鉴
// @MCP:prompt 适用场景：当用户需要「搜索游戏图鉴」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolSearchEncyclopedia
// @MCP:param keyword {"default":"","maxLength":100,"type":"string"}
// @MCP:param kind {"default":"","enum":["","building","item","recipe","technology","resource"],"type":"string"}
// @MCP:param tag {"default":"","maxLength":100,"type":"string"}
// @MCP:param limit {"default":20,"maximum":50,"minimum":1,"type":"integer"}
func SearchEncyclopedia(keyword, kind, tag string, limit int) (encyclopediaHelper.SearchResult, error) {
	return encyclopediaHelper.Search(keyword, kind, tag, limit)
}

// GetEncyclopediaEntry 职责：按键查询图鉴实体详情、属性、关联与科技说明。
// 使用：MCP 工具 get_encyclopedia_entry；边界：只接受已收录的 kind:id，不返回图标资源。
// @MCP:tool
// @MCP:name get_encyclopedia_entry
// @MCP:group encyclopedia
// @MCP:description 用搜索结果返回的原始 key 查询离线图鉴详情、属性、关联与科技说明。禁止直接拼接 key 或将数字 gameId 当作 key
// @MCP:displayName 查询图鉴条目
// @MCP:prompt 适用场景：当用户需要「查询图鉴条目」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetEncyclopediaEntry
// @MCP:param key {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required key
func GetEncyclopediaEntry(key string) (encyclopediaHelper.EntryDetail, error) {
	return encyclopediaHelper.Get(key)
}

// SearchEncyclopediaAchievements 职责：按关键词与分组检索成就说明及关联图鉴条目。
// 使用：MCP 工具 search_encyclopedia_achievements；边界：只读离线资料，不读取 Steam 或玩家存档进度。
// @MCP:tool
// @MCP:name search_encyclopedia_achievements
// @MCP:group encyclopedia
// @MCP:description 检索离线 Steam 成就说明、达成条件与关联图鉴条目；只读，不读取玩家成就进度
// @MCP:displayName 搜索游戏成就
// @MCP:prompt 适用场景：当用户需要「搜索游戏成就」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolSearchEncyclopediaAchievements
// @MCP:param keyword {"default":"","maxLength":100,"type":"string"}
// @MCP:param group {"default":"","enum":["","gathering","construction","icarus","exploration","production","power","challenge","combat"],"type":"string"}
// @MCP:param limit {"default":20,"maximum":50,"minimum":1,"type":"integer"}
func SearchEncyclopediaAchievements(keyword, group string, limit int) (encyclopediaHelper.AchievementSearchResult, error) {
	return encyclopediaHelper.SearchAchievements(keyword, group, limit)
}
