package mcp

// 文件职责：封装内置 MCP Server 与 in-memory Client/Host 连接，提供工具注册、清单获取、调用与关闭能力。
// 使用：service/agent 将业务工具注册为 ToolSpec，通过 Host 暴露给模型调用。
// 边界：只做协议适配、panic 保护与错误转换；不包含业务校验、不监听网络端口。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolSpec 描述一个待注册到 MCP Server 的工具。
// 使用：AgentService 按权限过滤后交给 NewHost；边界：InputSchema 必须是 JSON Schema 对象，Handler 负责业务校验。
type ToolSpec struct {
	// Name 职责：工具名称；使用：tools/list 与 tools/call 路由；边界：snake_case 且唯一。
	Name string
	// Description 职责：工具说明；使用：模型选择工具；边界：不包含敏感信息。
	Description string
	// ReadOnly 职责：是否只读；使用：annotations.readOnlyHint；边界：仅提示，不作为授权依据。
	ReadOnly bool
	// Destructive 职责：是否具有破坏性；使用：annotations.destructiveHint；边界：仅非只读工具有效。
	Destructive bool
	// InputSchema 职责：参数 JSON Schema；使用：tools/list 返回；边界：由 Handler 再次校验实际参数。
	InputSchema json.RawMessage
	// Handler 职责：执行工具；使用：tools/call；边界：返回任意可序列化值或错误。
	Handler func(ctx context.Context, args json.RawMessage) (any, error)
}

// ToolDefinition 描述从 MCP Server 读取到的工具定义。
// 使用：service/agent 转换为 LLM 工具定义；边界：Schema 保持服务端原始 JSON。
type ToolDefinition struct {
	// Name 职责：工具名称；使用：传给模型；边界：来自 tools/list。
	Name string
	// Description 职责：工具说明；使用：传给模型；边界：来自 tools/list。
	Description string
	// InputSchema 职责：参数 Schema；使用：传给模型；边界：序列化为 JSON Schema 对象。
	InputSchema json.RawMessage
}

// Host 持有内置 MCP Server 与已连接的客户端会话。
// 使用：AgentService 延迟初始化并复用；边界：Close 后不可继续调用，不暴露网络传输。
type Host struct {
	// server 职责：内置 MCP Server；使用：注册工具与未来扩展 HTTP 传输；边界：不直接对外暴露。
	server *mcp.Server
	// session 职责：in-memory 客户端会话；使用：ListTools/CallTool；边界：Close 后失效。
	session *mcp.ClientSession
}

// NewHost 创建 MCP Server、注册工具并通过 in-memory transport 连接客户端。
// 使用：AgentService 首次运行会话时调用；边界：连接失败返回错误并释放已建立会话。
func NewHost(ctx context.Context, version string, specs []ToolSpec) (*Host, error) {
	server := mcp.NewServer(&mcp.Implementation{Name: "DysonSphereBox", Version: version}, nil)
	for _, spec := range specs {
		current := spec
		annotations := &mcp.ToolAnnotations{ReadOnlyHint: current.ReadOnly}
		if !current.ReadOnly {
			destructive := current.Destructive
			annotations.DestructiveHint = &destructive
		}
		server.AddTool(&mcp.Tool{
			Name:        current.Name,
			Description: current.Description,
			InputSchema: current.InputSchema,
			Annotations: annotations,
		}, func(callCtx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return invokeTool(callCtx, current, request)
		})
	}
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, fmt.Errorf("连接内置 MCP Server 失败：%w", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "DysonSphereBoxAgentHost", Version: version}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		return nil, fmt.Errorf("连接内置 MCP Host 失败：%w", err)
	}
	return &Host{server: server, session: session}, nil
}

// invokeTool 在 panic 保护下执行工具并把结果转换为 MCP 文本结果。
// 使用：每个工具 Handler 统一入口；边界：业务错误与 panic 都转为 isError=true 的中文 JSON，不终止进程。
func invokeTool(ctx context.Context, spec ToolSpec, request *mcp.CallToolRequest) (result *mcp.CallToolResult, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = errorResult(fmt.Sprintf("工具 %s 执行异常：%v", spec.Name, recovered))
			err = nil
		}
	}()
	arguments := json.RawMessage("{}")
	if request != nil && request.Params != nil && len(request.Params.Arguments) > 0 {
		arguments = request.Params.Arguments
	}
	output, callErr := spec.Handler(ctx, arguments)
	if callErr != nil {
		return errorResult(callErr.Error()), nil
	}
	payload, marshalErr := json.Marshal(output)
	if marshalErr != nil {
		return errorResult("工具结果序列化失败"), nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(payload)}}}, nil
}

// errorResult 构造 MCP 错误工具结果。
// 使用：工具 Handler 返回错误时调用；边界：Content 为包含中文 error 字段的 JSON 文本。
func errorResult(message string) *mcp.CallToolResult {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(payload)}}, IsError: true}
}

// Tools 读取 MCP Server 当前暴露的工具清单。
// 使用：AgentService 缓存并转换为 LLM 工具定义；边界：失败返回错误，不返回本地缓存猜测结果。
func (host *Host) Tools(ctx context.Context) ([]ToolDefinition, error) {
	if host == nil || host.session == nil {
		return nil, errors.New("MCP Host 未初始化")
	}
	listed, err := host.session.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	definitions := make([]ToolDefinition, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		schema, marshalErr := json.Marshal(tool.InputSchema)
		if marshalErr != nil {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		definitions = append(definitions, ToolDefinition{Name: tool.Name, Description: tool.Description, InputSchema: schema})
	}
	return definitions, nil
}

// Call 通过 MCP 协议调用指定工具。
// 使用：AgentService 执行模型 tool_calls；边界：协议层失败返回 err，工具自身失败返回 isError=true 与文本内容。
func (host *Host) Call(ctx context.Context, name string, arguments json.RawMessage) (string, bool, error) {
	if host == nil || host.session == nil {
		return "", true, errors.New("MCP Host 未初始化")
	}
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	result, err := host.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		return "", true, err
	}
	var builder []byte
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			builder = append(builder, []byte(text.Text)...)
		}
	}
	return string(builder), result.IsError, nil
}

// Close 关闭客户端会话。
// 使用：应用退出或重建 Host 时调用；边界：失败只返回错误，不阻塞调用方清理流程。
func (host *Host) Close() error {
	if host == nil || host.session == nil {
		return nil
	}
	return host.session.Close()
}
