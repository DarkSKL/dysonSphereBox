package account

// 文件职责：通过当前会话读取账号头像审核及预览。
// 使用：资料弹窗的 Wails 入口；边界：预览只读取固定路由，不交付凭据、原始错误响应或重定向。

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	moderationAPI "DysonSphereBox/apiDefinition/moderation"
	systemAPI "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core/request"
)

// GetAvatarReview 职责：查询本人最新审核；使用：账号服务；边界：无记录状态由服务器返回。
func GetAvatarReview(ctx context.Context) (*systemAPI.PendingAvatarReview, error) {
	return getAvatarReview(ctx, ServerRequests())
}

// getAvatarReview 职责：按已认证请求计划读取审核状态；使用：线上和回环验证；边界：仅保留安全预览路径。
func getAvatarReview(ctx context.Context, adapter *request.Adapter) (*systemAPI.PendingAvatarReview, error) {
	result, err := request.Do[systemAPI.PendingAvatarReview](ctx, adapter, systemAPI.AvatarReviewAPI, request.Input{})
	if err != nil {
		return nil, accountFailure(systemAPI.AvatarReviewAPI, err)
	}
	sanitizeAvatarReview(&result)
	return &result, nil
}

// sanitizeAvatarReview 职责：清理交给前端的审核投影；使用：查询和上传回执；边界：预览路径不得携带凭据和查询参数。
func sanitizeAvatarReview(review *systemAPI.PendingAvatarReview) {
	path, err := url.Parse(review.PreviewURL)
	expectedSuffix := "/user/avatarReview/" + strconv.FormatUint(uint64(review.ReviewID), 10) + "/preview"
	review.PreviewURL = ""
	if err == nil && review.ReviewID > 0 && path.Scheme == "" && path.Host == "" && path.User == nil &&
		strings.HasPrefix(path.Path, "/") && !strings.HasPrefix(path.Path, "//") &&
		!strings.ContainsAny(path.Path, "\\?#") && strings.HasSuffix(path.Path, expectedSuffix) {
		review.PreviewURL = path.EscapedPath()
	}
	if review.Status == "approved" {
		review.ReviewFeedback = moderationAPI.ReviewFeedback{}
	}
}

// FetchAvatarReviewPreview 职责：鉴权读取本人待审图片；使用：审核预览；边界：只交付允许的位图数据串。
func FetchAvatarReviewPreview(ctx context.Context, reviewID uint) (string, error) {
	return fetchAvatarReviewPreview(ctx, ServerRequests(), reviewID)
}

// fetchAvatarReviewPreview 职责：限制预览大小并验证媒体类型；使用：线上和回环验证；边界：错误提示不含 HTTP 内容。
func fetchAvatarReviewPreview(ctx context.Context, adapter *request.Adapter, reviewID uint) (string, error) {
	if reviewID == 0 {
		return "", errors.New("头像审核编号无效")
	}
	desc := systemAPI.AvatarReviewPreviewAPI
	var preview string
	err := request.Stream(ctx, adapter, desc, request.Input{
		PathParams: struct{ ReviewID uint }{ReviewID: reviewID},
	}, func(_ context.Context, resp *http.Response) error {
		data, err := io.ReadAll(io.LimitReader(resp.Body, avatarByteLimit+1))
		if err != nil || len(data) == 0 || len(data) > avatarByteLimit {
			return errors.New("头像预览读取失败或超过 2 MiB")
		}
		kind := http.DetectContentType(data)
		switch kind {
		case "image/jpeg", "image/png", "image/webp":
			preview = "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
			return nil
		default:
			return errors.New("头像预览格式无效")
		}
	})
	if detail := request.Details(err); detail != nil {
		if detail.Status == http.StatusNotFound {
			return "", errors.New("头像预览已不可用")
		}
		return "", accountFailure(desc, err)
	}
	if err != nil {
		return "", err
	}
	return preview, nil
}
