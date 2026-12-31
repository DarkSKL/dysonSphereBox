package market

// 文件职责：对齐 Slim 资源市场公开与个性化数据。
// 使用：服务按协议将请求和响应投影到 Wails。
// 边界：忽略未知响应字段，可选的审核信息仅由服务端授权返回。

// Path 职责：替换动态路径参数；使用：资源市场桥接；边界：不含会话凭据。
type Path struct {
	// ID 职责：资源或评价编号；使用：替换动态路径参数；边界：正整数。
	ID uint `json:"id"`
	// Code 职责：资源分享短码；使用：替换动态路径参数；边界：八位。
	Code string `json:"code"`
}

// ReportInput 职责：举报内容；使用：资源市场桥接；边界：不含会话凭据。
type ReportInput struct {
	// TargetType 职责：目标类型；使用：举报内容；边界：资源或评价。
	TargetType string `json:"targetType"`
	// TargetID 职责：目标编号；使用：举报内容；边界：正整数。
	TargetID uint `json:"targetId"`
	// Reason 职责：原因；使用：举报内容；边界：五至五百字符。
	Reason string `json:"reason"`
}

// ReplyInput 职责：提交作者回复；使用：资源市场桥接；边界：不含会话凭据。
type ReplyInput struct {
	// Reply 职责：回复正文；使用：提交作者回复；边界：最多五百字符。
	Reply string `json:"reply"`
}

// LikeInput 职责：设置点赞；使用：资源市场桥接；边界：不含会话凭据。
type LikeInput struct {
	// ModKey 职责：模组键；使用：设置点赞；边界：仅模组。
	ModKey string `json:"modKey,omitempty"`
	// DisplayName 职责：模组名；使用：设置点赞；边界：仅模组。
	DisplayName string `json:"displayName,omitempty"`
	// Liked 职责：目标状态；使用：设置点赞；边界：取消传假。
	Liked bool `json:"liked"`
}

// VoteInput 职责：投票模组分类；使用：资源市场桥接；边界：不含会话凭据。
type VoteInput struct {
	// ModKey 职责：模组键；使用：投票模组分类；边界：不含版本。
	ModKey string `json:"modKey"`
	// DisplayName 职责：模组名；使用：投票模组分类；边界：遵循市场协议。
	DisplayName string `json:"displayName"`
	// CategoryIDs 职责：投票编号；使用：投票模组分类；边界：空数组撤回。
	CategoryIDs []uint `json:"categoryIds"`
}
