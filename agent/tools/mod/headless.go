package mod

// 文件职责：处理无头服的存档、日志及启停。使用：通过现有开服服务操作。边界：不重写服务器参数和存档。

import (
	"context"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/toolkit"
	headless "DysonSphereBox/helper/modDependence/headless/contract"
)

// readHeadlessLogArgs 职责：指定日志来源与尾部行数。使用：查看最近输出。边界：最多 200 行。
type readHeadlessLogArgs struct {
	// Source 职责：日志源标识；使用：ReadServerLog；边界：为空使用默认日志源。
	Source string `json:"source"`
	// Lines 职责：返回的最大行数；使用：尾部截取；边界：默认 80。
	Lines int `json:"lines"`
}

// ToolReadHeadlessLog 职责：读取尾部日志。使用：按行数和字节上限截取。边界：不拆分 UTF-8 字符。
func (s Tools) ToolReadHeadlessLog() toolkit.Handler {
	return toolkit.Adapt(toolkit.AdaptOptions{Ready: toolkit.Require(s.Headless != nil, "开服服务不可用")}, func(in *readHeadlessLogArgs) (err error) {
		in.Source = strings.TrimSpace(in.Source)
		in.Lines, err = toolkit.BoundedLimit(in.Lines, 80, 200, "lines")
		return
	}, func(_ context.Context, input readHeadlessLogArgs) (map[string]any, error) {
		snapshot, err := s.Headless.ReadServerLog(input.Source)
		if err != nil {
			return nil, err
		}
		if snapshot == nil {
			return nil, errors.New("未获取到日志")
		}
		tail := snapshot.Lines[max(0, len(snapshot.Lines)-input.Lines):]
		lines := make([]string, len(tail))
		for i, line := range tail {
			lines[i] = line.Content
		}
		text := strings.Join(lines, "\n")
		truncated := snapshot.Truncated
		if len(text) > agentConstant.MaxLogTailBytes {
			cut := len(text) - agentConstant.MaxLogTailBytes
			for cut < len(text) && (text[cut]&0xC0) == 0x80 {
				cut++
			}
			text = text[cut:]
			truncated = true
		}
		source := input.Source
		if source == "" {
			source = "default"
		}
		return map[string]any{"text": text, "truncated": truncated, "source": source, "exists": snapshot.Exists}, nil
	}, nil)
}

// ToolListHeadlessArchives 职责：列出可选开服存档。使用：按业务顺序投影。边界：最多 100 项，不更改选择。
func (s Tools) ToolListHeadlessArchives() toolkit.Handler {
	return toolkit.AdaptEmpty(toolkit.AdaptOptions{Guard: toolkit.Require(s.Headless != nil, "开服服务不可用")}, func(context.Context) ([]headless.HeadlessArchiveOption, error) {
		return s.Headless.ListServerArchives()
	}, func(archives []headless.HeadlessArchiveOption) any {
		items, cut := toolkit.ClipSlice(archives, 100, func(v headless.HeadlessArchiveOption) map[string]any {
			return map[string]any{"name": v.Name, "sizeBytes": v.SizeBytes, "lastModifiedAt": v.LastModifiedAt}
		})
		return map[string]any{"items": items, "total": len(archives), "truncated": cut}
	})
}

// ToolStartHeadless 职责：启动无头服。使用：按当前配置启动。边界：复用业务服务的状态检查。
func (s Tools) ToolStartHeadless() toolkit.Handler {
	return toolkit.AdaptEmpty(s.mutation(s.Headless != nil, "开服服务不可用"), func(context.Context) (map[string]any, error) {
		result, err := s.Headless.StartEnvironment()
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"started": result.Started, "skipped": result.Skipped, "processId": result.ProcessID, "message": result.Message,
		}, nil
	}, nil)
}

// ToolStopHeadless 职责：停止无头服。使用：复核授权后调用。边界：不操作普通游戏进程。
func (s Tools) ToolStopHeadless() toolkit.Handler {
	return toolkit.AdaptEmpty(s.mutation(s.Headless != nil, "开服服务不可用"), func(context.Context) (map[string]any, error) {
		result, err := s.Headless.StopEnvironment()
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"stopped": result.Stopped, "skipped": result.Skipped, "processId": result.ProcessID, "message": result.Message,
		}, nil
	}, nil)
}
