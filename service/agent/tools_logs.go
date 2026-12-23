package agent

// 文件职责：实现系统诊断日志查询与健康状态只读 MCP 工具 Handler。
// 使用：query_system_logs、get_system_log_health；边界：只读取日志与状态，不删除日志、不导出诊断包、不打开目录。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	agentToolkit "DysonSphereBox/helper/agent/toolkit"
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

// toolQuerySystemLogs 查询系统诊断日志分页并附带采集健康摘要。
// 使用：query_system_logs；边界：pageSize 限制在 1～50，传入空多选数组保持“无结果”语义，返回省略日志目录路径。
func (s *AgentService) toolQuerySystemLogs(ctx context.Context, args json.RawMessage) (any, error) {
	var input querySystemLogsArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	if s.Deps.Logs == nil {
		return nil, errors.New("日志服务不可用")
	}
	keyword := strings.TrimSpace(input.Keyword)
	source := strings.TrimSpace(input.Source)
	sessionID := strings.TrimSpace(input.SessionID)
	operationID := strings.TrimSpace(input.OperationID)
	from := strings.TrimSpace(input.From)
	to := strings.TrimSpace(input.To)
	if len([]rune(keyword)) > 200 {
		return nil, errors.New("keyword 不能超过 200 个字符")
	}
	if len([]rune(source)) > 200 {
		return nil, errors.New("source 不能超过 200 个字符")
	}
	if len([]rune(sessionID)) > 120 {
		return nil, errors.New("sessionId 不能超过 120 个字符")
	}
	if len([]rune(operationID)) > 120 {
		return nil, errors.New("operationId 不能超过 120 个字符")
	}
	if len([]rune(from)) > 40 || len([]rune(to)) > 40 {
		return nil, errors.New("时间范围过长")
	}
	query := systemHelper.LogQuery{
		Keyword:     keyword,
		Source:      source,
		SessionID:   sessionID,
		OperationID: operationID,
		From:        from,
		To:          to,
		Page:        input.Page,
		PageSize:    input.PageSize,
	}
	if input.Namespaces != nil {
		query.Namespaces = make([]string, 0, len(input.Namespaces))
		for _, value := range input.Namespaces {
			trimmed := strings.TrimSpace(value)
			if trimmed == "" || len(trimmed) > 180 {
				return nil, errors.New("namespaces 每项不能为空且不超过 180 字符")
			}
			query.Namespaces = append(query.Namespaces, trimmed)
		}
	}
	if input.Levels != nil {
		query.Levels = make([]string, 0, len(input.Levels))
		for _, value := range input.Levels {
			trimmed := strings.TrimSpace(value)
			switch trimmed {
			case "Debug", "Info", "Warn", "Error", "Fatal":
				query.Levels = append(query.Levels, trimmed)
			default:
				return nil, fmt.Errorf("无效日志级别：%s", trimmed)
			}
		}
	}
	if input.Handlers != nil {
		query.Handlers = make([]string, 0, len(input.Handlers))
		for _, value := range input.Handlers {
			trimmed := strings.TrimSpace(value)
			switch trimmed {
			case "User", "System", "Unknown":
				query.Handlers = append(query.Handlers, trimmed)
			default:
				return nil, fmt.Errorf("无效日志触发者：%s", trimmed)
			}
		}
	}
	if query.Page == 0 {
		query.Page = 1
	}
	if query.Page < 1 {
		return nil, errors.New("page 必须大于等于 1")
	}
	if query.PageSize == 0 {
		query.PageSize = 20
	}
	if query.PageSize < 1 || query.PageSize > 50 {
		return nil, errors.New("pageSize 必须在 1 到 50 之间")
	}
	result, err := s.Deps.Logs.ListLogs(query)
	if err != nil {
		return nil, err
	}
	health := s.Deps.Logs.GetLogHealth()
	return map[string]any{
		"items":     result.Items,
		"total":     result.Total,
		"page":      result.Page,
		"pageSize":  result.PageSize,
		"warning":   result.Warning,
		"truncated": result.Total > int64(result.Page*result.PageSize),
		"health":    logHealthSummary(health),
	}, nil
}

// toolGetSystemLogHealth 返回系统日志采集与索引健康摘要。
// 使用：get_system_log_health；边界：不返回日志目录路径，只返回可诊断状态与告警文本。
func (s *AgentService) toolGetSystemLogHealth(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &struct{}{}); err != nil {
		return nil, err
	}
	if s.Deps.Logs == nil {
		return nil, errors.New("日志服务不可用")
	}
	return logHealthSummary(s.Deps.Logs.GetLogHealth()), nil
}

// logHealthSummary 职责：裁剪日志健康状态为模型可用摘要；使用：日志查询与健康工具；边界：省略实际目录路径。
func logHealthSummary(health systemHelper.LogHealth) map[string]any {
	return map[string]any{
		"file": map[string]any{
			"fileError":       health.File.FileError,
			"fallback":        health.File.Fallback,
			"memoryCount":     health.File.MemoryCount,
			"dropped":         health.File.Dropped,
			"noiseSuppressed": health.File.NoiseSuppressed,
		},
		"sessionId":  health.File.SessionID,
		"indexError": health.IndexError,
		"pending":    health.Pending,
		"warning":    logHealthWarning(health),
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
