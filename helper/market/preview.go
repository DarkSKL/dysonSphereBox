package market

// 文件职责：按已知的详情版本读取并校验预览正文。
// 使用：市场预览、复制和内联导入共用；边界：版号仅参与本地缓存，上传仍按原文件摘要校验下载。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core/request"
	"DysonSphereBox/helper/system/account"
)

// ReadResourcePreview 职责：取得与当前详情同版的预览；使用：登录态或游客的详情调用方；边界：只缓存通过版本校验的正文。
func ReadResourcePreview(ctx context.Context, key string, r api.ResourceDetailDTO) (api.BlueprintPreview, error) {
	adapter := account.ServerRequests()
	desc := api.PreviewAPI.For(key)
	in := Input(key, r.ID)
	in.CacheVariant = previewRevision(r)
	expected := strings.ToLower(strings.TrimSpace(r.SHA256))
	preview, err := request.DoValidated(ctx, adapter, desc, in, func(work context.Context, candidate api.BlueprintPreview) error {
		code := candidate.BlueprintCode
		if expected != "" {
			if !matchesPreviewDigest(r, expected, code) {
				return Failure("checksumMismatch", "资源正文与版本详情不符，请刷新后重试")
			}
			return nil
		}

		// 历史接口无正文摘要时，校验大小并从网络回读详情，确认读取期间没有切版。
		if r.FileSize > 0 && int64(len(code)) != r.FileSize && !previewMayOmitBOM(r, code) {
			return Failure("checksumMismatch", "资源正文与版本详情不符，请刷新后重试")
		}
		currentInput := Input(key, r.ID)
		currentInput.Force = true
		current, err := execute[api.ResourceDetailDTO](work, adapter, api.DetailAPI.For(key), currentInput)
		if err != nil {
			return err
		}
		if current.ID != r.ID || current.State != r.State || previewRevision(current) != in.CacheVariant {
			return Failure("requestConflict", "读取正文期间资源版本或状态已变化，请刷新后重试")
		}
		return nil
	})
	if err != nil {
		return api.BlueprintPreview{}, requestFailure(err)
	}
	if r.Title != "" {
		preview.Name = r.Title
	}
	return preview, nil
}

// previewRevision 职责：将同一资源的快照按有效版本区分；使用：客户端缓存和历史版本复核；边界：有摘要时忽略与正文无关的编辑时间。
func previewRevision(r api.ResourceDetailDTO) string {
	identity := strings.ToLower(strings.TrimSpace(r.SHA256))
	if identity == "" {
		identity = strings.Join([]string{r.VersionLabel, r.UpdatedAt, strconv.FormatInt(r.FileSize, 10)}, "\x00")
	}
	return strings.Join([]string{r.ResourceType, r.Source, strconv.Itoa(r.VersionNumber), identity}, "\x00")
}

// matchesPreviewDigest 职责：将预览正文与发布摘要比对；使用：带摘要的详情；边界：上传型只额外允许去掉一枚 UTF-8 BOM。
func matchesPreviewDigest(r api.ResourceDetailDTO, expected, code string) bool {
	digest := sha256.Sum256([]byte(code))
	if hex.EncodeToString(digest[:]) == expected {
		return true
	}
	if !previewMayOmitBOM(r, code) {
		return false
	}
	digest = sha256.Sum256([]byte("\uFEFF" + code))
	return hex.EncodeToString(digest[:]) == expected
}

// previewMayOmitBOM 职责：限定上传件去 BOM 的兼容检查；使用：摘要和长度校验；边界：内联资源及已带 BOM 的正文不能走该分支。
func previewMayOmitBOM(r api.ResourceDetailDTO, code string) bool {
	return r.Source == "upload" && !strings.HasPrefix(code, "\uFEFF") &&
		(r.FileSize == 0 || r.FileSize == int64(len(code))+3)
}
