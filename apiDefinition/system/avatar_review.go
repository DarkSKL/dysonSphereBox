package system

// 文件职责：定义账号头像审核的查询、预览和作者结果。
// 使用：账号请求和 Wails；边界：预览必须通过本人会话请求。

import moderationAPI "DysonSphereBox/apiDefinition/moderation"

// APIURLAvatarReview 职责：查询本人最新审核；使用：资料弹窗；边界：无记录返回 none。
const APIURLAvatarReview = "/user/avatarReview"

// APIURLAvatarReviewPreview 职责：定位待审图片；使用：认证预览请求；边界：审核 ID 绑定路径。
const APIURLAvatarReviewPreview = "/user/avatarReview/{{ReviewID}}/preview"

// PendingAvatarReview 职责：承载最新头像审核；使用：上传回执和审核查询；边界：仅交付本人可见字段。
type PendingAvatarReview struct {
	// ReviewFeedback 职责：提供审核反馈；使用：未通过提示；边界：通过时省略。
	moderationAPI.ReviewFeedback
	// ReviewID 职责：标识审核记录；使用：读取预览；边界：无记录时省略。
	ReviewID uint `json:"reviewId,omitempty"`
	// Status 职责：提供审核状态；使用：资料弹窗；边界：无记录为 none。
	Status string `json:"status"`
	// PreviewURL 职责：报告预览路径；使用：指示预览可用；边界：必须使用登录态通过 Wails 读取。
	PreviewURL string `json:"previewUrl,omitempty"`
	// Reason 职责：提供审核原因；使用：作者提示；边界：可省略。
	Reason string `json:"reason,omitempty"`
	// CreatedAt 职责：记录创建时间；使用：状态展示；边界：保留服务端格式。
	CreatedAt string `json:"createdAt,omitempty"`
	// UpdatedAt 职责：记录最近更新时间；使用：状态展示；边界：保留服务端格式。
	UpdatedAt string `json:"updatedAt,omitempty"`
}
