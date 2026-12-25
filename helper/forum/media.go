package forum

// 文件职责：通过 Wails AssetServer 中间件提供论坛远端媒体鉴权代理与受控本地预览服务。
// 使用：在 main.go 中挂载 MediaProxyMiddleware，供 WebView 的 <img> 和 <video> 读取图片及支持 Range 的 MP4。
// 边界：不向前端暴露 x-token；本地预览仅允许访问经由本应用文件对话框或拖入图片校验登记的令牌路径。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	api "DysonSphereBox/apiDefinition/forum"
	"DysonSphereBox/core/request"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// 媒体中间件拦截路径前缀与本地预览登记表容量上限。
const (
	// remoteMediaPrefix 拦截已发布帖子或回复中的远端图片和 MP4 读取。
	remoteMediaPrefix = "/__dsbox/forum/media/"
	// feedbackMediaPrefix 职责：匹配反馈私图；使用：共用鉴权媒体代理；边界：与论坛资源分开寻址。
	feedbackMediaPrefix = "/__dsbox/feedback/media/"
	// authorBannerPrefix 拦截指定作者个人主页封面的鉴权图片代理读取。
	authorBannerPrefix = "/__dsbox/forum/author-banner/"
	// authorAvatarProxyPrefix 拦截论坛分享卡片等 Canvas 场景使用的同源作者头像代理读取。
	authorAvatarProxyPrefix = "/__dsbox/forum/avatar-proxy"
	// localPreviewPrefix 拦截编辑器中本地选中图片和 MP4 的受控预览。
	localPreviewPrefix = "/__dsbox/forum/local-preview/"
	// maxLocalPreviewEntries 限制本地预览映射表上限，避免长会话内存增长；需显著大于单帖 32 张图片上限以防草稿编辑误淘汰。
	maxLocalPreviewEntries = 256
)

// localPreviewEntry 保存已登记本地媒体预览文件的元数据。
// 职责：将随机令牌映射到经过校验的本地路径与 MIME 类型。
// 使用：RegisterLocalPreview 写入，serveLocalPreview 读取。
// 边界：只保存来自系统文件对话框并经 InspectLocalFile 校验的路径。
type localPreviewEntry struct {
	// path 职责：本地文件绝对路径；使用：http.ServeContent 打开读取；边界：受控路径。
	path string
	// contentType 职责：图片或视频 MIME 类型；使用：设置响应头；边界：非空。
	contentType string
	// name 职责：文件展示名；使用：ServeContent 辅助；边界：基名。
	name string
	// cleanup 仅由暂存方为其自建副本提供，用户文件永远留空。
	cleanup func()
}

// localPreviewWriter 职责：固定本地预览的禁止缓存策略；使用：ServeContent；边界：保留原有 Range 响应。
type localPreviewWriter struct{ http.ResponseWriter }

// WriteHeader 职责：在响应提交时重设缓存策略；使用：ServeContent 的成功及错误分支；边界：原状态码不变。
func (writer localPreviewWriter) WriteHeader(status int) {
	writer.Header().Set("Cache-Control", "no-store")
	writer.ResponseWriter.WriteHeader(status)
}

// localPreviewRegistry 维护编辑器待上传媒体的受控本地预览令牌映射。
// 职责：安全隔离前端预览请求与本机文件系统路径。
// 使用：RegisterLocalPreview、RevokeLocalPreviews 与 serveLocalPreview 并发访问。
// 边界：超过上限时按最旧登记顺序淘汰。
var localPreviewRegistry = struct {
	mu       sync.RWMutex
	entries  map[string]localPreviewEntry
	order    []string
	capacity int
}{
	entries:  make(map[string]localPreviewEntry),
	capacity: maxLocalPreviewEntries,
}

// ensureLocalPreviewCapacity 职责：按会话调整本地预览容量；使用：更新限制时同步；边界：不限量时依赖编辑器显式释放。
func ensureLocalPreviewCapacity(limits api.ForumLimits) {
	desired := max(maxLocalPreviewEntries, limits.Post.MaxImages*4)
	if limits.Post.UnlimitedResources || limits.Reply.UnlimitedResources {
		desired = 0
	}
	localPreviewRegistry.mu.Lock()
	localPreviewRegistry.capacity = desired
	localPreviewRegistry.mu.Unlock()
}

// RegisterLocalPreview 为编辑器选中的本地图片或 MP4 注册受控预览 URL。
// 职责：生成不可预测令牌并返回相对路径 /__dsbox/forum/local-preview/{token}。
// 使用：ForumService.SelectImages 与 SelectVideo 在文件校验通过后调用。
// 边界：仅登记已校验的图片或视频文件；超限时自动淘汰最早条目。
func RegisterLocalPreview(file InspectedFile) (token string, previewURL string) {
	return RegisterLocalPreviewWithCleanup(file, nil)
}

// RegisterLocalPreviewWithCleanup 职责：登记可回收的预览；使用：反馈拖图暂存后传入副本清理方法；边界：仅在释放或淘汰时执行一次。
func RegisterLocalPreviewWithCleanup(file InspectedFile, cleanup func()) (token string, previewURL string) {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	token = hex.EncodeToString(buf[:])

	localPreviewRegistry.mu.Lock()
	limit := localPreviewRegistry.capacity
	for limit > 0 && len(localPreviewRegistry.order) >= limit {
		evict := localPreviewRegistry.order[0]
		localPreviewRegistry.order = localPreviewRegistry.order[1:]
		if release := localPreviewRegistry.entries[evict].cleanup; release != nil {
			defer release()
		}
		delete(localPreviewRegistry.entries, evict)
	}
	localPreviewRegistry.entries[token] = localPreviewEntry{
		path:        file.Path,
		contentType: file.ContentType,
		name:        file.Name,
		cleanup:     cleanup,
	}
	localPreviewRegistry.order = append(localPreviewRegistry.order, token)
	localPreviewRegistry.mu.Unlock()
	return token, localPreviewPrefix + token
}

// RevokeLocalPreviews 释放编辑器不再使用的本地预览令牌。
// 职责：草稿清空、移除附件或页面离开时清理映射项。
// 使用：ForumService.ReleaseLocalPreviews 调用。
// 边界：忽略未知或已失效令牌，不删除用户磁盘文件。
func RevokeLocalPreviews(tokens []string) {
	if len(tokens) == 0 {
		return
	}
	removeSet := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token != "" {
			removeSet[token] = struct{}{}
		}
	}
	if len(removeSet) == 0 {
		return
	}

	localPreviewRegistry.mu.Lock()
	for token := range removeSet {
		if release := localPreviewRegistry.entries[token].cleanup; release != nil {
			defer release()
		}
		delete(localPreviewRegistry.entries, token)
	}
	nextOrder := localPreviewRegistry.order[:0]
	for _, token := range localPreviewRegistry.order {
		if _, removed := removeSet[token]; !removed {
			nextOrder = append(nextOrder, token)
		}
	}
	localPreviewRegistry.order = nextOrder
	localPreviewRegistry.mu.Unlock()
}

// SelectImagePaths 职责：按业务限额展示桌面多图选择器；使用：论坛和市场传入各自单图上限；边界：取消返回空路径列表，调用方仍须校验图片。
func SelectImagePaths(ctx context.Context, maxBytes int64) ([]string, error) {
	if ctx == nil {
		return nil, InvalidInput("桌面运行上下文尚未就绪")
	}
	title := "选择正文图片（JPEG / PNG / GIF / WebP）"
	if maxBytes > 0 {
		title += " 单张不超过 " + FormatByteLimit(maxBytes)
	}
	paths, err := runtime.OpenMultipleFilesDialog(ctx, runtime.OpenDialogOptions{
		Title: title,
		Filters: []runtime.FileFilter{
			{DisplayName: "支持的图片 (*.png;*.jpg;*.jpeg;*.gif;*.webp)", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp"},
		},
	})
	if err != nil {
		return nil, InvalidInput("打开图片选择器失败")
	}
	return paths, nil
}

// InspectAndRegisterImages 批量校验本地图片路径并登记受控本地预览令牌。
// 职责：统一复用 InspectLocalFile 与 RegisterLocalPreview，将有效图片路径转换为前端编辑器槽位 DTO。
// 使用：ForumService.SelectImages 与 ForumService.PrepareImages 调用。
// 边界：不限量或未指定数量时接收整批文件；任一文件校验失败时回滚本批次已登记的预览令牌并返回明确错误。
// 逻辑流：1. 清洗空白路径并校验数量上限 => 2. 逐个执行魔数与体积校验 => 3. 登记预览令牌并组装 DTO => 4. 失败时撤销已登记令牌。
func InspectAndRegisterImages(rawPaths []string, maxCount int) ([]api.SelectedLocalFile, error) {
	limits := ActiveLimits("")
	if limits.Post.UnlimitedResources || limits.Reply.UnlimitedResources || maxCount <= 0 {
		maxCount = 0
	} else {
		maxCount = min(maxCount, limits.Post.MaxImages)
	}
	return inspectImages(rawPaths, maxCount, limits.Files, true)
}

// InspectAndRegisterImagesWithLimit 职责：校验并登记选图与拖入路径；使用：论坛和市场按各自张数、单图限制调用；边界：任一失败撤销整批预览。
func InspectAndRegisterImagesWithLimit(rawPaths []string, maxCount int, maxBytes int64) ([]api.SelectedLocalFile, error) {
	return inspectImages(rawPaths, maxCount, api.FileLimits{MaxImageBytes: maxBytes}, false)
}

// inspectImages 职责：按业务配置批量核验并登记图片；使用：论坛与市场共用；边界：市场沿用自己的像素和数量策略。
func inspectImages(rawPaths []string, maxCount int, limits api.FileLimits, fromForum bool) ([]api.SelectedLocalFile, error) {
	paths := make([]string, 0, len(rawPaths))
	for _, rawPath := range rawPaths {
		if trimmed := strings.TrimSpace(rawPath); trimmed != "" {
			paths = append(paths, trimmed)
		}
	}
	if len(paths) == 0 {
		return []api.SelectedLocalFile{}, nil
	}
	if (!fromForum || maxCount > 0) && len(paths) > maxCount {
		return nil, InvalidInput("当前最多还能选择 " + strconv.Itoa(maxCount) + " 张图片")
	}

	selected := make([]api.SelectedLocalFile, 0, len(paths))
	registeredTokens := make([]string, 0, len(paths))
	for _, path := range paths {
		inspected, err := inspectLocalFile("image", path, limits, fromForum)
		if err != nil {
			RevokeLocalPreviews(registeredTokens)
			return nil, err
		}
		token, previewURL := RegisterLocalPreview(inspected)
		registeredTokens = append(registeredTokens, token)
		selected = append(selected, api.SelectedLocalFile{
			Path:         inspected.Path,
			Name:         inspected.Name,
			Size:         inspected.Size,
			Ext:          inspected.Ext,
			ContentType:  inspected.ContentType,
			PreviewURL:   previewURL,
			PreviewToken: token,
		})
	}
	return selected, nil
}

// StageAndRegisterDroppedImages 批量暂存无法解析磁盘路径的拖入图片并登记受控本地预览令牌。
// 职责：将前端回退传入的图片 Base64 内容逐张校验落盘并生成统一的编辑器槽位 DTO。
// 使用：ForumService.StageDroppedImages 调用。
// 边界：不限量或未指定数量时接收整批文件；任一文件校验失败时撤销本批次预览令牌并清理已创建的临时目录。
// 逻辑流：1. 校验数量上限 => 2. 按会话单图上限暂存并校验 => 3. 登记预览令牌 => 4. 失败时回滚令牌与临时文件。
func StageAndRegisterDroppedImages(inputs []api.DroppedImageFileInput, maxCount int) ([]api.SelectedLocalFile, error) {
	limits := ActiveLimits("")
	if limits.Post.UnlimitedResources || limits.Reply.UnlimitedResources || maxCount <= 0 {
		maxCount = 0
	} else {
		maxCount = min(maxCount, limits.Post.MaxImages)
	}
	return stageImages(inputs, maxCount, limits.Files, true)
}

// StageAndRegisterDroppedImagesWithLimit 职责：批量暂存和登记内存图片；使用：按论坛或市场生效限额解码；边界：任一失败清理本批次令牌和临时目录。
func StageAndRegisterDroppedImagesWithLimit(inputs []api.DroppedImageFileInput, maxCount int, maxBytes int64) ([]api.SelectedLocalFile, error) {
	return stageImages(inputs, maxCount, api.FileLimits{MaxImageBytes: maxBytes}, false)
}

// stageImages 职责：按业务配置批量核验并登记图片；使用：论坛与市场共用；边界：市场沿用自己的像素和数量策略。
func stageImages(inputs []api.DroppedImageFileInput, maxCount int, limits api.FileLimits, fromForum bool) ([]api.SelectedLocalFile, error) {
	if len(inputs) == 0 {
		return []api.SelectedLocalFile{}, nil
	}
	if (!fromForum || maxCount > 0) && len(inputs) > maxCount {
		return nil, InvalidInput("当前最多还能选择 " + strconv.Itoa(maxCount) + " 张图片")
	}

	selected := make([]api.SelectedLocalFile, 0, len(inputs))
	registeredTokens := make([]string, 0, len(inputs))
	stagedDirs := make([]string, 0, len(inputs))
	for _, item := range inputs {
		inspected, err := stageDroppedImage(item.Name, item.ContentBase64, limits, fromForum)
		if err != nil {
			RevokeLocalPreviews(registeredTokens)
			for _, dir := range stagedDirs {
				_ = os.RemoveAll(dir)
			}
			return nil, err
		}
		stagedDirs = append(stagedDirs, filepath.Dir(inspected.Path))
		token, previewURL := RegisterLocalPreview(inspected)
		registeredTokens = append(registeredTokens, token)
		selected = append(selected, api.SelectedLocalFile{
			Path:         inspected.Path,
			Name:         inspected.Name,
			Size:         inspected.Size,
			Ext:          inspected.Ext,
			ContentType:  inspected.ContentType,
			PreviewURL:   previewURL,
			PreviewToken: token,
		})
	}
	return selected, nil
}

// MediaProxyMiddleware 返回挂载在 Wails AssetServer 上的论坛媒体代理中间件。
// 职责：拦截远端论坛媒体代理与编辑器受控本地预览请求，其余路径原样交给默认资源服务器。
// 使用：main.go 配置 assetserver.Options.Middleware 时传入。
// 边界：仅接受 GET 和 HEAD 方法；严禁透传 x-token 或开放任意本地路径读取。
func MediaProxyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		switch {
		case strings.HasPrefix(req.URL.Path, marketMediaPrefix):
			serveMarketMedia(writer, req)
		case strings.HasPrefix(req.URL.Path, remoteMediaPrefix), strings.HasPrefix(req.URL.Path, authorBannerPrefix),
			strings.HasPrefix(req.URL.Path, feedbackMediaPrefix):
			serveRemoteMedia(writer, req)
		case req.URL.Path == authorAvatarProxyPrefix:
			serveAvatarProxy(writer, req)
		case strings.HasPrefix(req.URL.Path, localPreviewPrefix):
			serveLocalPreview(writer, req)
		default:
			next.ServeHTTP(writer, req)
		}
	})
}

// mediaErrorStatus 将请求失败映射为 WebView 可处理的本地媒体响应状态。
func mediaErrorStatus(err error) int {
	if detail := request.Details(err); detail != nil {
		switch detail.Kind {
		case request.AuthRequired, request.Unauthorized, request.Stale:
			return http.StatusUnauthorized
		case request.PasswordRequired:
			return http.StatusConflict
		case request.BuildFailed, request.TransportFailed:
			return http.StatusBadGateway
		}
	}
	return http.StatusNotFound
}

// serveLocalPreview 使用 http.ServeContent 提供编辑器本地选中图片或 MP4 的预览（原生支持 Range）。
func serveLocalPreview(writer http.ResponseWriter, req *http.Request) {
	writer.Header().Set("Cache-Control", "no-store")
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := strings.TrimPrefix(req.URL.Path, localPreviewPrefix)
	localPreviewRegistry.mu.RLock()
	entry, ok := localPreviewRegistry.entries[token]
	localPreviewRegistry.mu.RUnlock()
	// 蓝图令牌仅用于 Wails 取码授权和释放，不通过本机媒体路由返回文件原文。
	if !ok || strings.HasPrefix(entry.contentType, "text/plain") {
		http.NotFound(writer, req)
		return
	}
	file, err := os.Open(entry.path)
	if err != nil {
		http.NotFound(writer, req)
		return
	}
	defer file.Close()

	writer.Header().Set("Content-Type", entry.contentType)
	writer.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(localPreviewWriter{writer}, req, entry.name, time.Time{}, file)
}
