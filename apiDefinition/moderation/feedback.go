package moderation

// 文件职责：定义跨业务的作者审核反馈和同步拦截载荷。
// 使用：作者侧 HTTP、WebSocket 与 Wails DTO 共用；边界：仅包含作者可见字段。

// ReviewFeedback 职责：承载作者审核反馈；使用：嵌入审核回执；边界：历史记录和通过结果可省略。
type ReviewFeedback struct {
	// RejectKind 职责：区分待完善和违规；使用：结果文案；边界：旧记录为空。
	RejectKind string `json:"rejectKind,omitempty"`
	// Suggestions 职责：提供修正建议；使用：重编辑提示；边界：通过时为空。
	Suggestions []string `json:"suggestions,omitempty"`
	// IssueTags 职责：标识问题类别；使用：前端映射标签；边界：服务端可省略。
	IssueTags []string `json:"issueTags,omitempty"`
}

// FailureDetails 职责：保留作者可见的同步拦截详情；使用：HTTP 业务失败及联机房名校验；边界：仅提取约定字段。
type FailureDetails struct {
	// ErrorCode 职责：标识拦截类型；使用：前端选择提示；边界：旧联机协议可省略。
	ErrorCode string `json:"errorCode,omitempty"`
	// Reason 职责：提供脱敏原因；使用：向作者展示；边界：旧联机协议可省略。
	Reason string `json:"reason"`
	// Suggestions 职责：提供修改建议；使用：向作者展示；边界：旧联机协议可省略。
	Suggestions []string `json:"suggestions"`
	// Fields 职责：标识拦截字段；使用：定位输入；边界：联机协议可省略。
	Fields []string `json:"fields"`
}
