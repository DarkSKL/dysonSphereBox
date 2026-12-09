package source

// 文件职责：下载 GitHub 附件并向进度统计暴露实际响应长度。
// 使用：更新包和校验文件准备流程。
// 边界：资产 ID 来自列表查询；不处理 SHA256 校验、解压或替换。

import (
	"context"
	"fmt"
	"io"

	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// DownloadReleaseAsset 职责：按 ID 获取附件字节流；使用：校验和更新包下载；边界：读取方负责关闭返回流。
// 逻辑流：1. 查询附件缓存 => 2. 选择公开直链或认证 API => 3. 返回包含总长度的响应流。
func (source *Source) DownloadReleaseAsset(ctx context.Context, _ *selfupdate.Release, assetID int64) (io.ReadCloser, error) {
	asset, ok := source.assets[assetID]
	if !ok {
		return nil, fmt.Errorf("github release asset not found: %d", assetID)
	}
	endpoint, accept, api := asset.BrowserDownloadURL, "application/octet-stream, */*", false
	if asset.URL != "" && (source.token != "" || endpoint == "") {
		endpoint, accept, api = asset.URL, "application/octet-stream", true
	}
	if endpoint == "" {
		return nil, fmt.Errorf("github release asset %d has no download URL", assetID)
	}
	response, err := source.get(ctx, source.downloadClient, endpoint, accept, api)
	if err != nil {
		return nil, fmt.Errorf("download github release asset %d: %w", assetID, err)
	}
	return &assetDownloadReader{ReadCloser: response.Body, contentLength: response.ContentLength}, nil
}

// 职责：保留附件响应长度；使用：主更新包进度统计；边界：读取关闭仍委托原始流。
type assetDownloadReader struct {
	// ReadCloser 职责：提供 HTTP 响应流；使用：下载准备读取；边界：不预读内容。
	io.ReadCloser
	// contentLength 职责：保存响应头中的长度；使用：下载进度分母；边界：负数表示未知。
	contentLength int64
}

// ContentLength 职责：返回实际响应长度；使用：进度读取器；边界：未知长度保留负数。
func (reader *assetDownloadReader) ContentLength() int64 {
	return reader.contentLength
}
