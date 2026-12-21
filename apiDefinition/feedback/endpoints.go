package feedback

// 文件职责：声明反馈星系请求及其大小、时限和认证契约。
// 使用：反馈 helper 和应用请求目录。
// 边界：结果实时获取，批量查询使用服务端既有的 POST 接口。

import (
	"net/http"
	"strings"
	"time"

	api "DysonSphereBox/apiDefinition"
)

// 反馈查询和写入复用一致的有界 JSON 策略，均要求已验证会话。
var (
	MapAPI      = feedbackAPI("feedback.map", "查询反馈星图", http.MethodGet, PathMap)
	PreviewAPI  = feedbackAPI("feedback.preview", "查询反馈预览", http.MethodGet, PathPreview)
	PreviewsAPI = feedbackAPI("feedback.previews", "批量查询反馈预览", http.MethodPost, PathPreviews)
	DetailAPI   = feedbackAPI("feedback.detail", "查询反馈详情", http.MethodGet, PathDetail)
	MineAPI     = feedbackAPI("feedback.mine", "查询我的反馈", http.MethodGet, PathMine)
	// ImageAPI 职责：鉴权读取反馈图；使用：媒体代理；边界：只允许受控 OSS 跳转。
	ImageAPI = imageAPI("feedback.image", http.MethodGet)
	// ImageHeadAPI 职责：读取相同图片的元数据；使用：媒体代理；边界：不读取正文。
	ImageHeadAPI  = imageAPI("feedback.imageHead", http.MethodHead)
	PublishAPI    = uploadAPI("feedback.publish", "发布反馈", PathPublish)
	EditAPI       = uploadAPI("feedback.edit", "编辑反馈", PathEdit)
	ReplyAPI      = uploadAPI("feedback.reply", "回复反馈", PathReply)
	LikeAPI       = feedbackAPI("feedback.like", "更新反馈点赞", http.MethodPost, PathLike)
	WithdrawAPI   = feedbackAPI("feedback.withdraw", "撤回反馈", http.MethodPost, PathWithdraw)
	SeenAPI       = feedbackAPI("feedback.seen", "确认查看反馈", http.MethodPost, PathSeen)
	NoticesAPI    = feedbackAPI("feedback.notices", "查询反馈提醒", http.MethodGet, PathNotices)
	ReadNoticeAPI = feedbackAPI("feedback.readNotice", "确认反馈提醒", http.MethodPost, PathReadNotice)
)

// feedbackAPI 固定反馈接口的认证、响应形状及资源上限。
func feedbackAPI(id, description, method, path string) *api.ApiDesc {
	return &api.ApiDesc{
		ID: id, Description: description, URL: path, Method: method, Auth: api.AuthVerified,
		Timeout: 10 * time.Second, RequestLimit: 16 << 10,
		Envelope: api.EnvelopePolicy{RequireMessage: true, RequireData: true, ObjectData: true},
	}
}

// imageAPI 职责：将服务端路由转为鉴权流计划；使用：图片代理传入 ID；边界：302 只由代理处理。
func imageAPI(id, method string) *api.ApiDesc {
	desc := feedbackAPI(id, "读取反馈图片", method, strings.Replace(ImagePath, ":id", "{{ID}}", 1))
	desc.Response, desc.OSSRedirect, desc.Timeout = api.RangeResponse, true, 2*time.Minute
	return desc
}

// uploadAPI 职责：延长有图写入时限；使用：发布、编辑和留言；边界：普通 JSON 沿用原时限。
func uploadAPI(id, description, path string) *api.ApiDesc {
	desc := feedbackAPI(id, description, http.MethodPost, path)
	desc.UploadTimeout = 2 * time.Minute
	return desc
}

// Endpoints 职责：提供反馈请求目录；使用：应用启动加载；边界：返回独立列表。
func Endpoints() []*api.ApiDesc {
	return []*api.ApiDesc{MapAPI, PreviewAPI, PreviewsAPI, DetailAPI, MineAPI, PublishAPI,
		EditAPI, ReplyAPI, LikeAPI, WithdrawAPI, SeenAPI, NoticesAPI, ReadNoticeAPI, ImageAPI, ImageHeadAPI}
}
