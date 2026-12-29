package agent

import (
	"DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/service/system"
	"context"
	"encoding/json"
)

// gameToolArgs 是游戏桥 MCP 参数，插件负责验证具体能力的 args。
type gameToolArgs struct {
	Name        string         `json:"name"`
	Args        map[string]any `json:"args"`
	SessionID   string         `json:"sessionId"`
	OperationID string         `json:"operationId"`
	Search      string         `json:"search"`
	Offset      int            `json:"offset"`
}

// toolBrowseGameTools 转发游戏目录浏览请求。
func (s *AgentService) toolBrowseGameTools(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	return (&system.GameBridgeOperations{}).BrowseGameTools(ctx, a.Search, a.Offset)
}

// toolQueryGame 转发只读查询。
func (s *AgentService) toolQueryGame(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	return (&system.GameBridgeOperations{}).QueryGame(ctx, a.Name, a.Args)
}

// toolPreviewGame 转发动作预览。
func (s *AgentService) toolPreviewGame(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	return (&system.GameBridgeOperations{}).PreviewGame(ctx, a.Name, a.Args)
}

// toolExecuteGame 转发已授权的动作提交。
func (s *AgentService) toolExecuteGame(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	return (&system.GameBridgeOperations{}).ExecuteGame(ctx, a.Name, a.Args, a.SessionID, a.OperationID)
}

// toolGameActionResult 转发原操作回执查询。
func (s *AgentService) toolGameActionResult(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	return (&system.GameBridgeOperations{}).GameActionResult(ctx, a.SessionID, a.OperationID)
}
