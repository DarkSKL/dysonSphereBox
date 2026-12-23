package feedback

// 文件职责：定义反馈发布前置门槛。
// 使用：反馈编辑器拉取实时阈值；边界：服务端未下发时客户端采用默认值。

// Limits 职责：返回当前反馈阈值；使用：Wails 读取；边界：兼容缺省字段。
type Limits struct {
	// Precheck 职责：提供反馈发布门槛；使用：作者侧界面；边界：缺省时兼容历史响应。
	Precheck *StarPrecheck `json:"precheck,omitempty"`
}

// StarPrecheck 职责：区分有图和无图的有效字数；使用：反馈发布和编辑；边界：不作用于留言。
type StarPrecheck struct {
	// StarMinChars 职责：提供无图反馈字数；使用：作者侧界面；边界：缺省时兼容历史响应。
	StarMinChars *int `json:"starMinChars,omitempty"`
	// StarWithImageMinChars 职责：提供有图反馈字数；使用：作者侧界面；边界：缺省时兼容历史响应。
	StarWithImageMinChars *int `json:"starWithImageMinChars,omitempty"`
}
