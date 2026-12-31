package market

// 文件职责：定义市场治理写入与成功回执。
// 使用：桌面版务下架、隐藏评价及作者回复。
// 边界：治理理由只随请求发送，最终状态和评分由服务端给出。

// ModerateTakeDownRequest 职责：传递治理下架参数；使用：资源详情；边界：资源编号在路径中。
type ModerateTakeDownRequest struct {
	// Reason 职责：说明下架原因；使用：服务端审计；边界：去除首尾空白后 2 至 200 个字符。
	Reason string `json:"reason"`
}

// ResourceState 职责：返回资源状态；使用：下架回执；边界：不包含发布审核记录。
type ResourceState struct {
	// ID 职责：标识资源；使用：定位失效的详情；边界：正整数。
	ID uint `json:"id"`
	// State 职责：标识处置结果；使用：确认下架；边界：重复下架仍返回 takenDown。
	State string `json:"state"`
}

// ModerateHideReviewRequest 职责：传递评价区治理参数；使用：隐藏评价或作者回复；边界：两者共用评价编号。
type ModerateHideReviewRequest struct {
	// Target 职责：区分评价与作者回复；使用：指定 review 或 reply；边界：空值按 review 处理。
	Target string `json:"target"`
	// Reason 职责：说明隐藏原因；使用：服务端审计；边界：去除首尾空白后 2 至 200 个字符。
	Reason string `json:"reason"`
}

// Rating 职责：承载最新评分统计；使用：评价区治理成功后同步资源；边界：仅统计可见评价。
type Rating struct {
	// RatingAvg 职责：承载平均分；使用：详情和列表；边界：无评价时为零。
	RatingAvg float64 `json:"ratingAvg"`
	// RatingCount 职责：承载有效评价数；使用：详情和列表；边界：不含已隐藏评价。
	RatingCount int64 `json:"ratingCount"`
	// RatingDist 职责：承载各星级计数；使用：资源详情；边界：键为一至五星。
	RatingDist map[string]int64 `json:"ratingDist"`
}

// ModerateHideReviewResult 职责：返回处置目标与评分；使用：市场评价区写后刷新；边界：仅隐藏回复时评分保持不变。
type ModerateHideReviewResult struct {
	// ReviewID 职责：定位评价；使用：识别处置行；边界：隐藏回复时同样返回所属评价编号。
	ReviewID uint `json:"reviewId"`
	// ResourceID 职责：定位所属资源；使用：刷新详情和评价分页；边界：与评价编号分开处理。
	ResourceID uint `json:"resourceId"`
	// Target 职责：确认隐藏对象；使用：选择提示文案；边界：仅 review 或 reply。
	Target string `json:"target"`
	// State 职责：确认处置状态；使用：成功回执；边界：重复隐藏仍返回 hidden。
	State string `json:"state"`
	// Rating 职责：返回最新评分；使用：更新所属资源；边界：由服务端计算。
	Rating Rating `json:"rating"`
}
