package system

// 文件职责：承载地图种子 MCP 工具契约注释与输入 Schema，供 cmd/mcpgen 生成只读工具注册表。
// 使用：service/agent/generate.go 扫描 service/system 目录；实际执行由 AgentService 的种子工具 Handler 完成。
// 边界：仅声明元数据；不实现计算、不读取前端资源、不检查权限域（只读域始终启用）。

// agentStartSeedSearchTaskContract 职责：承载 start_seed_search_task 的工具契约。
// 使用：cmd/mcpgen 读取并绑定 toolStartSeedSearchTask。
// 边界：仅声明参数和边界；实际任务创建与后台查询由 AgentService 实现。
// @MCP:tool
// @MCP:name start_seed_search_task
// @MCP:description 启动异步种子区间搜索任务并立即返回任务句柄；支持找恒星（mode=star）和找星系（mode=galaxy，可用 Composite/CompositeAnd/CompositeOr 统计星系内满足条件的恒星数量）及 SpectrDistance 周围恒星条件；默认搜索 00000000–99999999、默认规则匹配出生恒星并只输出前 32 个命中种子且标记截断；完成后自动收到系统任务通知，无需反复查询进度；可用 get_seed_task 复查、cancel_seed_task 取消
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolStartSeedSearchTask
// @MCP:param mode {"default":"star","enum":["star","galaxy"],"type":"string","description":"搜索模式：star 找恒星（返回命中恒星）；galaxy 找星系（用 Composite、CompositeAnd、CompositeOr 统计满足条件的恒星数量）"}
// @MCP:param startSeed {"type":"string","pattern":"^[0-9]{1,8}$","default":"00000000","description":"包含起始种子，1 至 8 位十进制数字，省略时为 00000000"}
// @MCP:param endSeed {"type":"string","pattern":"^[0-9]{1,8}$","default":"99999999","description":"包含结束种子，1 至 8 位十进制数字，省略时为 99999999，区间长度最多 100000000 个种子"}
// @MCP:param params {"type":"object","additionalProperties":false,"default":{"starCount":64,"resourceMultiplier":1,"hiveInitialColonize":1,"hiveMaxDensity":1},"description":"游戏参数，省略时使用默认值：starCount=64、resourceMultiplier=1、hiveInitialColonize=1、hiveMaxDensity=1","properties":{"starCount":{"type":"integer","minimum":32,"maximum":64,"default":64},"resourceMultiplier":{"type":"number","enum":[0.1,0.5,0.8,1,1.5,2,3,5,8,100],"default":1},"hiveInitialColonize":{"type":"number","enum":[0.01,0.25,0.5,0.75,1,1.5,2],"default":1},"hiveMaxDensity":{"type":"number","enum":[1,1.5,2,2.5,3],"default":1}}}
// @MCP:param rule {"type":"object","minProperties":1,"default":{"type":"Birth"},"description":"筛选规则；支持 And/Or、CompositeAnd/CompositeOr、Composite 星系统计、SpectrDistance（周围指定光谱恒星数量/距离）与 16 类叶条件；Composite 的 condition 统计匹配恒星数（Eq/Gte/Lte）；SpectrDistance 使用 spectr 单字符串与 countCondition、distanceCondition；原油阈值按每秒产量传入；不支持 HiveCount 与实际矿量字段","required":["type"],"properties":{"type":{"type":"string","enum":["And","Or","CompositeAnd","CompositeOr","Composite","SpectrDistance","StarType","Spectr","Luminosity","DysonRadius","AverageVeinAmount","PlanetCount","SatelliteCount","TidalLockCount","PlanetInDysonCount","GasCount","GasRate","OceanType","ThemeId","Birth","BirthDistance","XDistance"]},"rules":{"type":"array","minItems":1,"maxItems":16,"items":{"type":"object"}},"rule":{"type":"object","description":"Composite 内的子规则"},"condition":{"type":"object","required":["type","value"],"description":"标量条件 {type,value:number} 或区间条件 {type,value:[min,max]}","properties":{"type":{"type":"string","enum":["Eq","Neq","Lt","Lte","Gt","Gte","Between","NotBetween"]},"value":{}}},"countCondition":{"type":"object","required":["type","value"],"description":"标量条件 {type,value:number} 或区间条件 {type,value:[min,max]}","properties":{"type":{"type":"string","enum":["Eq","Neq","Lt","Lte","Gt","Gte","Between","NotBetween"]},"value":{}}},"distanceCondition":{"type":"object","required":["type","value"],"description":"标量条件 {type,value:number} 或区间条件 {type,value:[min,max]}","properties":{"type":{"type":"string","enum":["Eq","Neq","Lt","Lte","Gt","Gte","Between","NotBetween"]},"value":{}}},"spectr":{"oneOf":[{"type":"array","minItems":1,"maxItems":8,"items":{"type":"string","enum":["M","K","G","F","A","B","O","X"]}},{"type":"string","enum":["M","K","G","F","A","B","O","X"]}]},"starType":{"type":"array","minItems":1,"maxItems":5,"items":{"type":"string","enum":["MainSeqStar","GiantStar","WhiteDwarf","NeutronStar","BlackHole"]}},"vein":{"type":"string","enum":["Iron","Copper","Silicium","Titanium","Stone","Coal","Oil","Fireice","Diamond","Fractal","Crysrub","Grat","Bamboo","Mag"]},"excludeGiant":{"type":"boolean","default":false},"includeGiant":{"type":"boolean","default":false},"ice":{"type":"boolean"},"iceMode":{"type":"string","enum":["all","ice","nonIce"],"default":"all"},"gasType":{"type":"integer","enum":[1011,1120,1121]},"oceanType":{"type":"integer","enum":[0,-2,-1,1000,1116]},"themeIds":{"type":"array","minItems":1,"maxItems":25,"items":{"type":"integer","minimum":1,"maximum":25}},"all":{"type":"boolean","default":false}}}
// @MCP:param maxHits {"type":"integer","minimum":1,"maximum":64,"default":32,"description":"返回的命中种子数量上限，默认 32；总命中数仍完整统计，超出时裁剪并标记 truncated"}
// @MCP:param maxStarsPerSeed {"type":"integer","minimum":1,"maximum":5,"default":1,"description":"每个命中种子返回的匹配恒星摘要数量上限"}
// @MCP:param includeMatchedStars {"type":"boolean","default":true,"description":"是否返回匹配恒星摘要"}
// @MCP:param batchSize {"type":"integer","enum":[16,32,64,128,256],"default":32,"description":"内部搜索批次大小"}
// @MCP:param concurrency {"type":"integer","minimum":1,"maximum":16,"default":4,"description":"并行搜索 Worker 数量，默认 4"}
func (service *SeedService) agentStartSeedSearchTaskContract() {}

// agentStartSeedGalaxyQueryTaskContract 职责：承载 start_seed_galaxy_query_task 的工具契约。
// 使用：cmd/mcpgen 读取并绑定 toolStartSeedGalaxyQueryTask。
// 边界：要求详细筛选；实际星系查询与结果投影由 AgentService 和前端执行。
// @MCP:tool
// @MCP:name start_seed_galaxy_query_task
// @MCP:description 启动异步单种子星系查询任务并立即返回任务句柄；支持 starSelector、include 与 planetFilter 筛选，省略时默认查询种子 00000001、第 1 颗恒星和完整内容；rule 不能为空对象，若提供必须包含 type 与完整规则；结果按 limits 与筛选条件裁剪并标记 truncated；完成后自动通知，可用 get_seed_task 复查、cancel_seed_task 取消
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolStartSeedGalaxyQueryTask
// @MCP:param seed {"type":"string","pattern":"^[0-9]{1,8}$","default":"00000001","description":"目标种子，1 至 8 位十进制数字，可输入 1 或 00000001，省略时为 00000001"}
// @MCP:param params {"type":"object","additionalProperties":false,"default":{"starCount":64,"resourceMultiplier":1,"hiveInitialColonize":1,"hiveMaxDensity":1},"description":"游戏参数，省略时使用默认值：starCount=64、resourceMultiplier=1、hiveInitialColonize=1、hiveMaxDensity=1","properties":{"starCount":{"type":"integer","minimum":32,"maximum":64,"default":64},"resourceMultiplier":{"type":"number","enum":[0.1,0.5,0.8,1,1.5,2,3,5,8,100],"default":1},"hiveInitialColonize":{"type":"number","enum":[0.01,0.25,0.5,0.75,1,1.5,2],"default":1},"hiveMaxDensity":{"type":"number","enum":[1,1.5,2,2.5,3],"default":1}}}
// @MCP:param starSelector {"type":"object","default":{"starNumbers":[1]},"description":"恒星选择器；starNumbers（1 开始，最多 8 个）与 rule 至少提供一项，同时提供时取交集；省略时默认选择第 1 颗恒星；rule 不能为空对象，若提供必须包含合法 type 与完整叶条件","additionalProperties":false,"properties":{"starNumbers":{"type":"array","default":[1],"minItems":1,"maxItems":8,"items":{"type":"integer","minimum":1,"maximum":64}},"rule":{"type":"object","minProperties":1,"description":"与搜索规则同结构，不能为空对象；必须包含 type；原油阈值按每秒产量传入","required":["type"]}}}
// @MCP:param include {"type":"array","minItems":1,"maxItems":5,"uniqueItems":true,"default":["galaxyResources","stars","planets","veins","gases"],"description":"要返回的内容范围，省略时返回全部内容","items":{"type":"string","enum":["galaxyResources","stars","planets","veins","gases"]}}
// @MCP:param planetFilter {"type":"object","default":{"all":true},"description":"行星筛选；省略时等价于 all=true；显式条件时多条件按且组合；all 不能与其他筛选条件同时使用","additionalProperties":false,"properties":{"all":{"type":"boolean","default":true,"description":"显式表示不额外筛选行星，不能与其他筛选条件同时使用"},"planetNumbers":{"type":"array","default":[],"minItems":1,"maxItems":8,"items":{"type":"integer","minimum":1}},"types":{"type":"array","default":[],"items":{"type":"string","enum":["Vocano","Desert","Gas","Ocean","Ice","None"]}},"themeIds":{"type":"array","default":[],"minItems":1,"maxItems":10,"items":{"type":"integer","minimum":1,"maximum":25}},"oceanTypes":{"type":"array","default":[],"items":{"type":"integer","enum":[0,-2,-1,1000,1116]}},"gasTypes":{"type":"array","default":[],"items":{"type":"integer","enum":[1011,1120,1121]}},"veinTypes":{"type":"array","default":[],"items":{"type":"string","enum":["Iron","Copper","Silicium","Titanium","Stone","Coal","Oil","Fireice","Diamond","Fractal","Crysrub","Grat","Bamboo","Mag"]}}}}
// @MCP:param limits {"type":"object","additionalProperties":false,"default":{"maxStars":2,"maxPlanetsPerStar":2,"maxVeinsPerPlanet":4,"maxResourceItems":6},"description":"输出数量上限；超出时裁剪并标记 truncated","properties":{"maxStars":{"type":"integer","minimum":1,"maximum":5,"default":2},"maxPlanetsPerStar":{"type":"integer","minimum":1,"maximum":5,"default":2},"maxVeinsPerPlanet":{"type":"integer","minimum":1,"maximum":6,"default":4},"maxResourceItems":{"type":"integer","minimum":1,"maximum":8,"default":6}}}
func (service *SeedService) agentStartSeedGalaxyQueryTaskContract() {}

// agentGetSeedTaskContract 职责：承载 get_seed_task 的工具契约。
// 使用：cmd/mcpgen 读取并绑定 toolGetSeedTask。
// 边界：只返回任务摘要/进度/结果，不返回原始对象。
// @MCP:tool
// @MCP:name get_seed_task
// @MCP:description 人工复查异步种子查询任务状态、进度、错误和成功结果；任务完成会自动通知，无需反复轮询
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetSeedTask
// @MCP:param taskId {"type":"string","minLength":1,"maxLength":80}
// @MCP:required taskId
func (service *SeedService) agentGetSeedTaskContract() {}

// agentCancelSeedTaskContract 职责：承载 cancel_seed_task 的工具契约。
// 使用：cmd/mcpgen 读取并绑定 toolCancelSeedTask。
// 边界：取消后任务进入 canceled，不自动重启。
// @MCP:tool
// @MCP:name cancel_seed_task
// @MCP:description 取消指定的异步种子查询任务并通知前端终止当前 Worker；取消后保留已确认进度，不自动重启
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolCancelSeedTask
// @MCP:param taskId {"type":"string","minLength":1,"maxLength":80}
// @MCP:required taskId
func (service *SeedService) agentCancelSeedTaskContract() {}
