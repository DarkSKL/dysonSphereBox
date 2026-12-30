package tasks

// 文件职责：共享按任务号查询和取消的适配入口。使用：种子与蓝图工具绑定对应的宿主回调。边界：仅解析操作号，归属检查始终在宿主完成。

import (
	"context"
	"errors"

	"DysonSphereBox/agent/toolkit"
)

// ByID 职责：校验单一任务号并保留当前上下文。使用：绑定查询或取消。边界：不可由输入指定会话、身份或额外选项。
func ByID(opts toolkit.AdaptOptions, run func(context.Context, string) (map[string]any, error)) toolkit.Handler {
	type reference struct {
		ID string `json:"taskId"`
	}
	return toolkit.Adapt(opts, func(in *reference) (err error) {
		in.ID, err = toolkit.TrimText(in.ID, "taskId", true, 0)
		return
	}, func(ctx context.Context, in reference) (map[string]any, error) {
		if run == nil {
			return nil, errors.New("任务服务不可用")
		}
		return run(ctx, in.ID)
	}, nil)
}
