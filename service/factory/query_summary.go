package factory

// 文件职责：提供量化数据集列表的只读查询函数，供 MCP 工具直调适配器使用。
// 使用：cmd/mcpgen 读取函数上的 @MCP 注释并生成 Agent 侧直调闭包，前端仍直接调用 Service.ListDatasets。
// 边界：复用现有数据集加载和状态码语义，不新增缓存、不运行联网发现、不暴露外部 Mod 数据。

import (
	"errors"

	"DysonSphereBox/helper/quant"
)

// DatasetList 职责：描述 list_datasets 工具返回的数据集条目集合。
// 使用：MCP 工具直调 GetDatasetList 时序列化返回。
// 边界：只包含数据集键、名称、版本与计数摘要，不包含配方或物品详情。
type DatasetList struct {
	// Items 职责：保存可用数据集摘要；使用：工具结果 items 字段；边界：无数据时保持空切片。
	Items []quant.DatasetInfo `json:"items"`
}

// GetDatasetList 职责：加载并返回原版量化数据集列表摘要。
// 使用：MCP 工具 list_datasets 的直调入口；量化页面初始化仍调用 Service.ListDatasets。
// 边界：状态码非 OK 时转为 Go 错误；仅返回原版数据集，不暴露全量配方。
// @MCP:tool
// @MCP:name list_datasets
// @MCP:group encyclopedia
// @MCP:description 列出可用量化数据集（一期仅原版）
// @MCP:displayName 查询数据集列表
// @MCP:prompt 适用场景：当用户需要「查询数据集列表」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
func GetDatasetList(service *Service) (DatasetList, error) {
	response := service.ListDatasets()
	if response.Status.Code != "" && response.Status.Code != "OK" {
		return DatasetList{}, errors.New(response.Status.Message)
	}
	items := make([]quant.DatasetInfo, 0, len(response.Data))
	items = append(items, response.Data...)
	return DatasetList{Items: items}, nil
}
