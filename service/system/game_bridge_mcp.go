package system

import (
	"context"
	"strings"
	"time"

	"DysonSphereBox/helper/gamebridge"
)

// GameBridgeOperations 职责：承载 AI 助手的游戏桥业务操作。使用：MCP Handler；边界：由 Agent 权限网关控制执行权限。
type GameBridgeOperations struct{}

// BrowseGameTools 职责：读取插件能力目录并分页返回摘要，按完整名称查询 Schema。
// 使用：AI 助手发现工具。边界：只读查询，动态编号不用于跨连接调用。
// @MCP:tool
// @MCP:name browse_game_tools
// @MCP:group game
// @MCP:description 分页搜索游戏插件工具；提供完整名称时返回工具 Schema
// @MCP:displayName 浏览游戏工具
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolBrowseGameTools
// @MCP:param search {"type":"string"}
// @MCP:param offset {"type":"integer","minimum":0}
// @MCP:prompt 根据返回的 nextOffset 翻页；执行前按完整名称读取输入 Schema。
func (*GameBridgeOperations) BrowseGameTools(ctx context.Context, search string, offset int) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	catalog, err := gamebridge.Discover(ctx)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, item := range catalog.Services {
		name, _ := item["name"].(string)
		if name == search {
			return item, nil
		}
		if strings.Contains(strings.ToLower(name), strings.ToLower(search)) {
			items = append(items, map[string]any{"name": name, "kind": item["kind"], "description": item["description"]})
		}
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(items) {
		offset = len(items)
	}
	end := min(offset+20, len(items))
	var next any
	if end < len(items) {
		next = end
	}
	return map[string]any{"total": len(items), "nextOffset": next, "items": items[offset:end]}, nil
}

// QueryGame 职责：调用游戏查询能力。使用：AI 助手读取游戏事实。边界：仅 query 类型。
// @MCP:tool
// @MCP:name query_game_tool
// @MCP:group game
// @MCP:description 按名称执行游戏只读查询
// @MCP:displayName 查询游戏状态
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolQueryGame
// @MCP:prompt 按目录中的完整名称和输入结构提供参数。
// @MCP:param name {"type":"string","minLength":1}
// @MCP:param args {"type":"object","additionalProperties":true}
// @MCP:required name,args
func (*GameBridgeOperations) QueryGame(ctx context.Context, name string, args map[string]any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return gamebridge.Call(ctx, name, "query", "", "", args)
}

// PreviewGame 职责：预览游戏动作。使用：执行前确认目标。边界：仅 action 的 preview 阶段。
// @MCP:tool
// @MCP:name preview_game_action
// @MCP:group game
// @MCP:description 预览插件游戏动作并获取会话编号
// @MCP:displayName 预览游戏动作
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolPreviewGame
// @MCP:prompt 预览后核对目标和结果再提交动作。
// @MCP:param name {"type":"string","minLength":1}
// @MCP:param args {"type":"object","additionalProperties":true}
// @MCP:required name,args
func (*GameBridgeOperations) PreviewGame(ctx context.Context, name string, args map[string]any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return gamebridge.Call(ctx, name, "preview", "", "", args)
}

// ExecuteGame 职责：提交游戏动作。使用：经 MCP 写入权限校验后调用。边界：按原操作编号提交，超时须查回。
// @MCP:tool
// @MCP:name execute_game_action
// @MCP:group game
// @MCP:description 执行已预览的游戏动作
// @MCP:displayName 执行游戏动作
// @MCP:domain game
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolExecuteGame
// @MCP:param name {"type":"string","minLength":1}
// @MCP:param args {"type":"object","additionalProperties":true}
// @MCP:param sessionId {"type":"string","minLength":1}
// @MCP:param operationId {"type":"string","minLength":1}
// @MCP:required name,args,sessionId,operationId
// @MCP:prompt 使用预览返回的会话编号和相同参数，为每个新动作提供唯一操作编号；超时或结果未确认时先按原编号查询回执。
func (*GameBridgeOperations) ExecuteGame(ctx context.Context, name string, args map[string]any, sessionID, operationID string) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return gamebridge.Call(ctx, name, "execute", sessionID, operationID, args)
}

// GameActionResult 职责：读取已经提交的操作回执。使用：执行结果未确认时查询。边界：不再次提交。
// @MCP:tool
// @MCP:name get_game_action_result
// @MCP:group game
// @MCP:description 按会话和操作编号查询游戏动作回执
// @MCP:displayName 查询游戏动作回执
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGameActionResult
// @MCP:prompt 使用原会话编号和操作编号查询，不重复提交。
// @MCP:param sessionId {"type":"string","minLength":1}
// @MCP:param operationId {"type":"string","minLength":1}
// @MCP:required sessionId,operationId
func (*GameBridgeOperations) GameActionResult(ctx context.Context, sessionID, operationID string) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return gamebridge.Call(ctx, "", "result", sessionID, operationID, nil)
}
