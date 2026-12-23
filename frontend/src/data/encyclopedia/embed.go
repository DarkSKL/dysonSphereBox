package encyclopedia

// 文件职责：嵌入离线图鉴数据文件，供 Go 后端 MCP 查询复用前端同一份静态数据。
// 使用：helper/encyclopedia 读取 manifest、分片、成就与科技说明；边界：只读嵌入文件，不访问网络、游戏文件或前端运行时。

import "embed"

// Assets 职责：保存图鉴静态 JSON 数据；使用：helper/encyclopedia 离线加载；边界：不包含图标资源与可执行内容。
//
//go:embed manifest.json building.json item.json recipe.json technology.json resource.json achievements.json technology-notes.json
var Assets embed.FS
