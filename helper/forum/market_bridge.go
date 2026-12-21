package forum

// 文件职责：为资源市场开放论坛的传输原语。
// 使用：市场 helper 提供自身接口、会话和文件契约。
// 边界：不切换论坛路由、错误策略或限制，不开放自定义 OSS 传输。

import (
	"context"
	"errors"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	api "DysonSphereBox/apiDefinition"
	forumAPI "DysonSphereBox/apiDefinition/forum"
	marketAPI "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core"
	"DysonSphereBox/core/request"
	"DysonSphereBox/helper/system/account"
)

// marketMediaPrefix 职责：匹配市场图片；使用：资产服务器分派；边界：不接受任意上游路径。
const marketMediaPrefix = "/__market_media__/"

// serveMarketMedia 职责：按服务器和登录身份代理市场图片；使用：WebView 的图片和探测请求；边界：查询串只供本机核对，认证信息仅发给已配置的服务器。
// 逻辑流：检查编号及请求方法 => 捕获对应会话并核对服务器 => 复用无凭据单跳 => 按白名单交付图片。
func serveMarketMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	endpoint := marketAPI.MediaAPI
	switch r.Method {
	case http.MethodGet:
	case http.MethodHead:
		endpoint = marketAPI.MediaHeadAPI
	default:
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw := strings.TrimPrefix(r.URL.Path, marketMediaPrefix)
	id, err := strconv.ParseUint(raw, 10, strconv.IntSize)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != raw {
		http.NotFound(w, r)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["server"]) != 1 || query.Get("server") == "" || len(query["session"]) > 1 {
		http.Error(w, "invalid scope", http.StatusBadRequest)
		return
	}
	key := query.Get("session")
	desc := endpoint.For(key)
	adapter := account.ServerRequests()
	session, err := adapter.Capture(desc, key)
	if err != nil {
		http.Error(w, "unauthorized", mediaErrorStatus(err))
		return
	}
	client, ok := session.Transport.(*core.HTTPClient)
	if !ok || strings.TrimRight(client.BaseURL(), "/") != strings.TrimRight(query.Get("server"), "/") {
		http.Error(w, "stale server", http.StatusUnauthorized)
		return
	}
	input := request.Input{Session: &session, SessionKey: key, PathParams: marketAPI.Path{ID: uint(id)}}
	started := false
	pass := func(resp *http.Response) error {
		contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if !isMarketImage(contentType) {
			return &request.Error{Kind: request.TransportFailed}
		}
		started = true
		return writeMedia(w, r.Method, resp, resp.StatusCode == http.StatusOK)
	}
	media := remoteMedia{kind: marketImageKind, id: id, sessionKey: key}
	if r.Method == http.MethodGet {
		image, loadErr := media.loadImage(r.Context(), session, pass)
		err = loadErr
		if image != nil && err == nil && session.Current != nil {
			err = session.Current()
		}
		if image != nil && err == nil {
			writeImage(w, r.Method, image, true)
			return
		}
	} else if image := sharedMediaCache().Lookup(media.cacheKey(session)); image != nil {
		if session.Current != nil {
			err = session.Current()
		}
		if err == nil {
			writeImage(w, r.Method, image, true)
			return
		}
	}
	if err == nil && !started {
		err = streamForumResource(r.Context(), adapter, desc, input, func(resp *http.Response, _ http.Header) error {
			return pass(resp)
		})
	}
	if err != nil && !started {
		status := mediaErrorStatus(err)
		if errors.Is(err, errInvalidOSSLocation) {
			status = http.StatusBadGateway
		}
		http.Error(w, http.StatusText(status), status)
	}
}

// isMarketImage 职责：校验市场配图类型；使用：直通与快照缓存；边界：不接受 HTML 或未经审查的子类型。
func isMarketImage(contentType string) bool {
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

// HasMarketImagePreview 职责：检查待传图片是否来自受控选图或拖入登记；使用：市场上传前复核；边界：不接收任意未登记路径，不返回令牌。
func HasMarketImagePreview(path string) bool {
	localPreviewRegistry.mu.RLock()
	defer localPreviewRegistry.mu.RUnlock()
	for _, item := range localPreviewRegistry.entries {
		if item.path == path && strings.HasPrefix(item.contentType, "image/") {
			return true
		}
	}
	return false
}

// StreamResource 职责：复用单跳下载；使用：市场封面和文件；边界：OSS 无凭据且仅限公网 HTTPS。
func StreamResource(ctx context.Context, adapter *request.Adapter, desc *api.ApiDesc, input request.Input, consume func(*http.Response, http.Header) error) error {
	return streamForumResource(ctx, adapter, desc, input, consume)
}

// SaveVerifiedDownload 职责：复用完整性校验；使用：市场下载回调；边界：调用者负责清理返回的临时文件。
func SaveVerifiedDownload(resp *http.Response, headers http.Header, resource forumAPI.Resource, ext string) (*VerifiedDownload, error) {
	return saveVerifiedDownload(resp, headers, resource, resource.ID, ext)
}

// WriteMultipart 职责：顺序流式写入表单；使用：市场发布和更新；边界：负责关闭表单，外层关闭管道。
func WriteMultipart(ctx context.Context, w *multipart.Writer, field string, data []byte, files []MultipartFilePart) error {
	return writeMultipart(ctx, w, field, data, files)
}
