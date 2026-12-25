package forum

// 文件职责：绑定论坛详情聚合的分页参数与计次策略。
// 使用：论坛 Wails 服务；边界：写入浏览量的调用不参与缓存或并发合并。

import (
	"context"
	"net/url"
	"strconv"

	api "DysonSphereBox/apiDefinition/forum"
)

// QueryPostBundle 职责：读取帖子详情聚合；使用：打开详情及后台复核；边界：后台与快照调用不计浏览。
func QueryPostBundle(ctx context.Context, input api.PostBundleRequest) (api.PostBundle, error) {
	call, err := IDInput(input.SessionKey, input.PostID)
	if err != nil {
		return api.PostBundle{}, err
	}
	if input.ReplyPageSize <= 0 {
		input.ReplyPageSize = 20
	}
	call.Query = url.Values{
		"replyPage": {strconv.Itoa(max(1, input.ReplyPage))}, "replyPageSize": {strconv.Itoa(min(50, input.ReplyPageSize))},
		"recordView": {strconv.FormatBool(input.RecordView)},
	}
	call.Force, call.SnapshotOnly = input.Force, input.SnapshotOnly
	desc := api.PostBundleAPI
	if input.RecordView {
		desc = api.PostBundleRecordAPI
	}
	return DoJSON[api.PostBundle](ctx, desc, call)
}
