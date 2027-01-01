package system

// 文件职责：读取诊断日志和健康状态。使用：按筛选字段或健康摘要查询。边界：保留空多选和省略多选的区别，不返回目录路径。

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"DysonSphereBox/agent/toolkit"
	systemHelper "DysonSphereBox/helper/system"
)

// querySystemLogsArgs 职责：query_system_logs 参数；使用：筛选与分页系统日志；边界：未传的筛选维度不限制结果。
type querySystemLogsArgs struct {
	// Keyword 职责：关键词；使用：摘要与证据字面量搜索；边界：可为空，最长 200 字符。
	Keyword string `json:"keyword"`
	// Namespaces 职责：模块多选；使用：匹配完整值或子命名空间；边界：省略表示不限，空数组表示无结果。
	Namespaces []string `json:"namespaces"`
	// Levels 职责：级别多选；使用：匹配任意选中级别；边界：省略表示不限，空数组表示无结果。
	Levels []string `json:"levels"`
	// Handlers 职责：触发者多选；使用：匹配任意选中触发者；边界：省略表示不限，空数组表示无结果。
	Handlers []string `json:"handlers"`
	// Source 职责：记录来源；使用：精确匹配；边界：可为空，最长 200 字符。
	Source string `json:"source"`
	// SessionID 职责：运行会话号；使用：精确匹配；边界：可为空，最长 120 字符。
	SessionID string `json:"sessionId"`
	// OperationID 职责：操作关联号；使用：查询同一次操作的事件；边界：可为空，最长 120 字符。
	OperationID string `json:"operationId"`
	// From 职责：起始时间；使用：按时间范围筛选；边界：RFC3339Nano，可为空。
	From string `json:"from"`
	// To 职责：结束时间；使用：按时间范围筛选；边界：RFC3339Nano，可为空。
	To string `json:"to"`
	// Page 职责：页码；使用：分页；边界：从 1 开始，默认 1。
	Page int `json:"page"`
	// PageSize 职责：每页条数；使用：分页；边界：1～50，默认 20。
	PageSize int `json:"pageSize"`
}

// normalize 职责：归一化单值与集合筛选。使用：分页前调用。边界：保留显式空数组，避免扩大查询范围。
func (in *querySystemLogsArgs) normalize() (err error) {
	if in.Keyword, err = toolkit.TrimText(in.Keyword, "keyword", false, 200); err != nil {
		return
	}
	if in.Source, err = toolkit.TrimText(in.Source, "source", false, 200); err != nil {
		return
	}
	if in.SessionID, err = toolkit.TrimText(in.SessionID, "sessionId", false, 120); err != nil {
		return
	}
	if in.OperationID, err = toolkit.TrimText(in.OperationID, "operationId", false, 120); err != nil {
		return
	}
	in.From, in.To = strings.TrimSpace(in.From), strings.TrimSpace(in.To)
	if utf8.RuneCountInString(in.From) > 40 || utf8.RuneCountInString(in.To) > 40 {
		return errors.New("时间范围过长")
	}
	for i, v := range in.Namespaces {
		v = strings.TrimSpace(v)
		if v == "" || len(v) > 180 {
			return errors.New("namespaces 每项不能为空且不超过 180 字符")
		}
		in.Namespaces[i] = v
	}
	for i, v := range in.Levels {
		v = strings.TrimSpace(v)
		if !slices.Contains([]string{"Debug", "Info", "Warn", "Error", "Fatal"}, v) {
			return fmt.Errorf("无效日志级别：%s", v)
		}
		in.Levels[i] = v
	}
	for i, v := range in.Handlers {
		v = strings.TrimSpace(v)
		if !slices.Contains([]string{"User", "System", "Unknown"}, v) {
			return fmt.Errorf("无效日志触发者：%s", v)
		}
		in.Handlers[i] = v
	}
	if in.Page < 0 {
		return errors.New("page 必须大于等于 1")
	}
	in.Page, in.PageSize, err = toolkit.NormalizePage(in.Page, in.PageSize, 20, 50)
	return
}

// logOptions 职责：统一日志服务检查。使用：日志查询与健康摘要。边界：只在调用时返回错误。
func (s Tools) logOptions() toolkit.AdaptOptions {
	return toolkit.AdaptOptions{Guard: toolkit.Require(s.Logs != nil, "日志服务不可用")}
}

// ToolQuerySystemLogs 职责：按页返回系统日志。使用：按条件查询。边界：只返回业务服务的脱敏内容。
func (s Tools) ToolQuerySystemLogs() toolkit.Handler {
	return toolkit.Adapt(s.logOptions(), (*querySystemLogsArgs).normalize, func(_ context.Context, in querySystemLogsArgs) (map[string]any, error) {
		query := systemHelper.LogQuery{Keyword: in.Keyword, Source: in.Source, SessionID: in.SessionID, OperationID: in.OperationID, From: in.From, To: in.To, Page: in.Page, PageSize: in.PageSize, Levels: in.Levels, Handlers: in.Handlers, Namespaces: in.Namespaces}
		result, err := s.Logs.ListLogs(query)
		if err != nil {
			return nil, err
		}
		health := s.Logs.GetLogHealth()
		return map[string]any{
			"items": result.Items, "total": result.Total,
			"page": result.Page, "pageSize": result.PageSize,
			"warning":   result.Warning,
			"truncated": result.Total > int64(result.Page*result.PageSize),
			"health":    logHealthSummary(health),
		}, nil
	}, nil)
}

// ToolGetSystemLogHealth 职责：读取采集与索引状态。使用：按需诊断。边界：不暴露绝对路径。
func (s Tools) ToolGetSystemLogHealth() toolkit.Handler {
	return toolkit.AdaptEmpty(s.logOptions(), func(context.Context) (systemHelper.LogHealth, error) { return s.Logs.GetLogHealth(), nil }, func(v systemHelper.LogHealth) any { return logHealthSummary(v) })
}

// logHealthSummary 职责：裁剪日志健康状态为模型可用摘要；使用：日志查询与健康工具；边界：省略实际目录路径。
func logHealthSummary(health systemHelper.LogHealth) map[string]any {
	return map[string]any{
		"file": map[string]any{
			"fileError": health.File.FileError, "fallback": health.File.Fallback,
			"memoryCount": health.File.MemoryCount, "dropped": health.File.Dropped,
			"noiseSuppressed": health.File.NoiseSuppressed,
		},
		"sessionId": health.File.SessionID, "indexError": health.IndexError,
		"pending": health.Pending, "warning": logHealthWarning(health),
	}
}

// logHealthWarning 职责：汇总采集健康告警文本；使用：日志工具 warning 字段；边界：只描述后端承载的状态，不包含前端缓存。
func logHealthWarning(health systemHelper.LogHealth) string {
	parts := make([]string, 0, 4)
	if health.File.FileError != "" {
		parts = append(parts, health.File.FileError)
	}
	if health.IndexError != "" {
		parts = append(parts, health.IndexError)
	}
	if health.File.MemoryCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 条后端日志只有内存副本，异常退出时可能丢失", health.File.MemoryCount))
	}
	if health.File.Dropped > 0 {
		parts = append(parts, fmt.Sprintf("文件写入失败后缓存已丢弃 %d 条记录", health.File.Dropped))
	}
	return strings.Join(parts, "；")
}
