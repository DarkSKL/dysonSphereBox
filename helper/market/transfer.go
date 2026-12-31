package market

// 文件职责：适配论坛传输原语，隔离不同会话的市场封面和下载。
// 使用：市场服务传入已复核的资源详情。
// 边界：只信任 Slim 的摘要，禁止把账号令牌或 OSS 地址交给前端。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"

	boxAPI "DysonSphereBox/apiDefinition"
	forumAPI "DysonSphereBox/apiDefinition/forum"
	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core"
	"DysonSphereBox/core/request"
	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
	"DysonSphereBox/helper/forum/mediacache"
	"DysonSphereBox/helper/system/account"
)

// Upload 职责：通过管道顺序上传元信息和文件；使用：新建或提交修订；边界：只序列化协议元信息，磁盘路径不外传。
func Upload(ctx context.Context, key string, id uint, meta api.PublishMeta, files []forum.MultipartFilePart) (api.PublishResult, error) {
	return upload(ctx, account.ServerRequests(), key, id, meta, files)
}

// upload 职责：挂接论坛表单编码器；使用：桌面发布及回环测试；边界：无论服务器何时结束响应，都等待文件句柄释放再返回。
func upload(ctx context.Context, adapter *request.Adapter, key string, id uint, meta api.PublishMeta, files []forum.MultipartFilePart) (api.PublishResult, error) {
	desc := api.PublishAPI
	if id != 0 {
		desc = api.UpdateAPI
		meta.ResourceType = ""
		meta.Source = ""
	}
	return multipartRequest[api.PublishResult](ctx, adapter, desc, Input(key, id), meta, files)
}

// multipartRequest 职责：发送仅含协议字段的 meta 和附件；使用：资源发布、修订与带图评价；边界：响应提前结束时也会关闭管道并等待文件释放。
func multipartRequest[T any](ctx context.Context, adapter *request.Adapter, desc *boxAPI.ApiDesc, in request.Input, meta any, files []forum.MultipartFilePart) (T, error) {
	data, err := json.Marshal(meta)
	if err != nil {
		var zero T
		return zero, Failure("invalid", "资源信息格式错误")
	}
	reader, pipe := io.Pipe()
	writer := multipart.NewWriter(pipe)
	in.Body, in.ContentType = reader, writer.FormDataContentType()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = pipe.CloseWithError(forum.WriteMultipart(ctx, writer, "meta", data, files))
	}()
	result, err := execute[T](ctx, adapter, desc, in)
	_ = reader.Close()
	<-done
	return result, err
}

// SubmitReview 职责：按附件选择评价传输方式；使用：提交评价；边界：两种传输都发送完整的原图保留列表。
func SubmitReview(ctx context.Context, key string, id uint, input api.ReviewRequest, files []forum.MultipartFilePart) (api.ReviewResult, error) {
	if input.KeepImageIDs == nil {
		input.KeepImageIDs = []uint{}
	}
	in := Input(key, id)
	if len(files) == 0 {
		in.Payload = input
		return Do[api.ReviewResult](ctx, api.ReviewAPI, in)
	}
	return multipartRequest[api.ReviewResult](ctx, account.ServerRequests(), api.ReviewAPI, in, input, files)
}

// Download 职责：校验下载文件；使用：导入和另存；边界：必须匹配资源记录与 Slim 声明的摘要和长度。
// 逻辑流：复核元数据 => 受控跟随至多一次跳转 => 论坛校验暂存 => 失败清理。
func Download(ctx context.Context, adapter *request.Adapter, key string, r api.ResourceDetailDTO, ext string) (*forum.VerifiedDownload, error) {
	if key == "" {
		return nil, Failure("unauthorized", "请先登录")
	}
	if r.ID == 0 || r.Source != "upload" || r.State != "visible" || r.FileSize <= 0 || len(r.SHA256) != 64 || ext == "" {
		return nil, Failure("invalidFile", "资源下载信息不完整")
	}
	var file *forum.VerifiedDownload
	err := forum.StreamResource(ctx, adapter, api.DownloadAPI, Input(key, r.ID), func(resp *http.Response, headers http.Header) error {
		trusted := headers
		if trusted == nil {
			trusted = resp.Header
		}
		if !strings.EqualFold(strings.TrimSpace(trusted.Get("X-Content-SHA256")), r.SHA256) {
			return Failure("checksumMismatch", "资源校验摘要缺失或已变化，请刷新后重试")
		}
		// 以已复核的文件名落盘，不允许 OSS 响应覆盖文件名或后缀。
		resp.Header.Del("Content-Disposition")
		headers.Del("Content-Disposition")
		var writeErr error
		file, writeErr = forum.SaveVerifiedDownload(resp, headers, forumAPI.Resource{ID: r.ID, Type: r.ResourceType, Source: r.Source, Name: r.FileName, Size: r.FileSize, SHA256: r.SHA256}, ext)
		return writeErr
	})
	if err != nil {
		file.Cleanup()
		return nil, requestFailure(err)
	}
	return file, nil
}

// coverCache 职责：合并相同封面请求并缓存图片；使用：读取版本化的封面；边界：账号、服务器、资源与版本相互隔离。
var coverCache = sync.OnceValue(func() *mediacache.Cache {
	dir, _ := (environment.Resolver{}).LibraryRoot("cache", "market-covers")
	return mediacache.New(dir, 24<<20, 150<<20)
})

// CoverURL 职责：将受控图片代理为本地数据地址；使用：列表与详情；边界：仅接受静态图片类型，跨会话结果作废。
// 逻辑流：捕获身份 => 读取版本缓存或走论坛单跳流 => 校验格式与当前会话 => 返回数据地址。
func CoverURL(ctx context.Context, key string, id uint, version string) (string, error) {
	desc := api.CoverAPI.For(key)
	adapter := account.ServerRequests()
	session, err := adapter.Capture(desc, key)
	if err != nil {
		return "", requestFailure(err)
	}
	in := Input(key, id)
	in.Session = &session
	cacheKey := mediacache.Key{Server: session.Transport.(*core.HTTPClient).BaseURL(), Subject: session.Subject, ID: uint64(id), Version: version, Kind: "market-cover"}
	fetch := func(unshare func()) (*mediacache.Image, error) {
		// 未命中封面缓存时才读取市场限额，沿用封面请求已捕获的服务器和会话。
		limitsInput := Input(key, 0)
		limitsInput.Session = &session
		limits, err := Do[api.LimitsDTO](ctx, api.LimitsAPI.For(key), limitsInput)
		if err != nil {
			return nil, err
		}
		maxCover := FileLimitBytes("cover", "", limits)
		var image *mediacache.Image
		err = forum.StreamResource(ctx, adapter, desc, in, func(resp *http.Response, _ http.Header) error {
			data, err := io.ReadAll(io.LimitReader(resp.Body, maxCover+1))
			if err != nil || int64(len(data)) > maxCover {
				return Failure("invalidFile", "封面读取失败或过大")
			}
			mime := http.DetectContentType(data)
			if mime != "image/webp" && mime != "image/jpeg" && mime != "image/png" {
				return Failure("invalidFile", "封面格式不受支持")
			}
			image = &mediacache.Image{Header: http.Header{"Content-Type": {mime}}, Data: data}
			return nil
		})
		return image, err
	}
	var image *mediacache.Image
	if version == "" {
		image, err = fetch(nil)
	} else {
		image, err = coverCache().Load(ctx, session.Scope.Context, cacheKey, fetch)
	}
	if err != nil {
		return "", requestFailure(err)
	}
	if image == nil || session.Current() != nil {
		return "", Failure("stale", "账号或服务器已切换")
	}
	return "data:" + image.Header.Get("Content-Type") + ";base64," + base64.StdEncoding.EncodeToString(image.Data), nil
}
