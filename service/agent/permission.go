package agent

// 文件职责：实现 MCP 工具统一权限网关，集中完成身份、会话、存在性、隐藏、组/工具权限、依赖、参数与安全限制校验。
// 使用：Host 调用前与 Handler 执行前统一调用；边界：不直接执行具体业务逻辑，不透传隐藏工具信息、配置值或密钥。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	agentConstant "DysonSphereBox/constant/agent"
	agentMCP "DysonSphereBox/helper/agent/mcp"
	helperAccount "DysonSphereBox/helper/system/account"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// 网关参数安全上限：防止异常大的工具参数占用解析与校验资源。
const maxGatewayArgumentsBytes = 1024 * 1024

// gatewayPermissionError 描述网关返回的结构化权限错误详情。
// 职责：与前端/模型约定统一错误协议；使用：PERMISSION_DENIED 或 TOOL_UNAVAILABLE；边界：隐藏工具不返回任何可识别字段。
type gatewayPermissionError struct {
	Code             string `json:"code"`
	Message          string `json:"message"`
	ToolDisplayName  string `json:"toolDisplayName,omitempty"`
	GroupDisplayName string `json:"groupDisplayName,omitempty"`
	Retryable        bool   `json:"retryable"`
	Action           string `json:"action"`
}

// gatewayFailurePayload 描述统一工具失败返回结构。
// 职责：包装 success=false 与 error；使用：网关拒绝时序列化；边界：不包含堆栈、内部配置或隐藏原因。
type gatewayFailurePayload struct {
	Success bool                   `json:"success"`
	Error   gatewayPermissionError `json:"error"`
}

// toolAuthorizationDecision 描述一次网关校验结果与内部审计信息。
// 职责：向执行入口提供拒绝内容与原因；使用：Host 拦截、会话调度与审计；边界：Content 为返回模型的 JSON，Reason 仅用于内部日志。
type toolAuthorizationDecision struct {
	Allowed bool
	Content string
	Code    string
	Reason  string
	Spec    toolSpec
	HasSpec bool
}

// gatewaySchemaCache 职责：缓存已编译的参数 Schema；使用：每次工具调用避免重复编译；边界：键仅包含 Schema 文本，不包含请求或用户数据。
var gatewaySchemaCache sync.Map

// gatewayAllowSchemaLoader 职责：拒绝外部 Schema 资源加载；使用：网关 Schema 编译器；边界：只允许内联自包含 Schema。
type gatewayAllowSchemaLoader struct{}

// Load 拒绝外部 Schema 引用，避免工具参数触发网络或磁盘访问。
func (gatewayAllowSchemaLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("external schema resource forbidden: %s", url)
}

// compileGatewaySchema 编译并缓存工具输入 Schema。
// 使用：validateGatewayArguments；边界：Schema 非法时返回错误并按参数校验失败处理。
func compileGatewaySchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	key := string(raw)
	if cached, ok := gatewaySchemaCache.Load(key); ok {
		return cached.(*jsonschema.Schema), nil
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(gatewayAllowSchemaLoader{})
	compiler.DefaultDraft(jsonschema.Draft2020)
	const location = "https://agent.invalid/tool-schema.json"
	if err := compiler.AddResource(location, document); err != nil {
		return nil, err
	}
	schema, err := compiler.Compile(location)
	if err != nil {
		return nil, err
	}
	actual, _ := gatewaySchemaCache.LoadOrStore(key, schema)
	return actual.(*jsonschema.Schema), nil
}

// validateGatewayArguments 执行网关级参数结构校验。
// 使用：权限校验通过后、Handler 执行前；边界：只验证 Schema 声明结构，业务参数规则仍由 Handler 校验。
func validateGatewayArguments(spec toolSpec, arguments json.RawMessage) error {
	if len(arguments) > maxGatewayArgumentsBytes {
		return fmt.Errorf("工具参数超过大小上限")
	}
	normalized := bytes.TrimSpace(arguments)
	if len(normalized) == 0 || bytes.Equal(normalized, []byte("null")) {
		normalized = []byte("{}")
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(normalized))
	if err != nil {
		return err
	}
	schema, err := compileGatewaySchema(spec.InputSchema)
	if err != nil {
		return err
	}
	return schema.Validate(value)
}

// permissionDeniedJSON 构造普通权限不足的统一返回。
// 使用：组权限、工具权限、身份会话异常与依赖阻断；边界：包含工具显示名与分组显示名，仅用于已知非隐藏工具。
func permissionDeniedJSON(spec toolSpec) string {
	payload := gatewayFailurePayload{
		Success: false,
		Error: gatewayPermissionError{
			Code:             agentConstant.ToolErrorCodePermissionDenied,
			Message:          agentConstant.ToolPermissionDeniedMessage,
			ToolDisplayName:  toolDisplayName(spec),
			GroupDisplayName: toolGroupDisplayName(spec.Group),
			Retryable:        false,
			Action:           agentConstant.ToolErrorActionStop,
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

// permissionDeniedForUnknownJSON 构造身份或会话异常时的权限拒绝返回。
// 使用：未知工具之外的内部鉴权失败；边界：不包含任何工具元数据或内部原因。
func permissionDeniedForUnknownJSON() string {
	payload := gatewayFailurePayload{
		Success: false,
		Error: gatewayPermissionError{
			Code:      agentConstant.ToolErrorCodePermissionDenied,
			Message:   agentConstant.ToolPermissionDeniedMessage,
			Retryable: false,
			Action:    agentConstant.ToolErrorActionStop,
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

// toolUnavailableJSON 构造高级隐藏或不存在工具的通用不可用返回。
// 使用：存在性、隐藏校验与直接构造调用；边界：不包含工具显示名、分组、隐藏状态或存在性信息。
func toolUnavailableJSON() string {
	payload := gatewayFailurePayload{
		Success: false,
		Error: gatewayPermissionError{
			Code:      agentConstant.ToolErrorCodeToolUnavailable,
			Message:   agentConstant.ToolUnavailableMessage,
			Retryable: false,
			Action:    agentConstant.ToolErrorActionStop,
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

// invalidArgumentsJSON 构造参数校验失败返回。
// 使用：网关 Schema 或大小限制失败；边界：不暴露内部路径、原始 Schema 或解析细节。
func invalidArgumentsJSON() string {
	payload := gatewayFailurePayload{
		Success: false,
		Error: gatewayPermissionError{
			Code:      agentConstant.ToolErrorCodeInvalidArguments,
			Message:   agentConstant.ToolInvalidArgumentsMessage,
			Retryable: false,
			Action:    agentConstant.ToolErrorActionStop,
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

// structuredToolFailure 描述从工具结果中解析出的停止型失败。
// 职责：供调度层识别 PERMISSION_DENIED 与 TOOL_UNAVAILABLE；使用：runLoop 中止判断；边界：只识别 success=false 且 action=STOP 的结构。
type structuredToolFailure struct {
	Success bool `json:"success"`
	Error   struct {
		Code             string `json:"code"`
		Message          string `json:"message"`
		ToolDisplayName  string `json:"toolDisplayName"`
		GroupDisplayName string `json:"groupDisplayName"`
		Retryable        bool   `json:"retryable"`
		Action           string `json:"action"`
	} `json:"error"`
}

// parsePermissionStop 解析工具结果是否为权限/不可用强制中止。
// 使用：会话工具循环与任务终止判断；边界：普通工具业务错误不会触发权限中止逻辑。
func parsePermissionStop(content string) (structuredToolFailure, bool) {
	var payload structuredToolFailure
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		return structuredToolFailure{}, false
	}
	if payload.Success || payload.Error.Action != agentConstant.ToolErrorActionStop {
		return structuredToolFailure{}, false
	}
	switch payload.Error.Code {
	case agentConstant.ToolErrorCodePermissionDenied, agentConstant.ToolErrorCodeToolUnavailable:
		return payload, true
	default:
		return structuredToolFailure{}, false
	}
}

// gatewayUserID 解析当前可信后端用户身份。
// 使用：审计与提示词缓存隔离；边界：账号登录时使用服务端确认的用户标识，未登录时使用本地桌面身份；不接受前端或模型传入的用户字段。
func gatewayUserID() (string, bool) {
	state := helperAccount.SessionState()
	if state.Authenticated {
		if state.User != nil && state.User.ID != 0 {
			return fmt.Sprintf("account:%d", state.User.ID), true
		}
		if strings.TrimSpace(state.SubjectID) != "" {
			return "account:" + strings.TrimSpace(state.SubjectID), true
		}
		return "", false
	}
	return "local", true
}

// gatewaySessionValid 校验当前工具调用所属聊天会话仍然有效。
// 使用：网关执行前校验；边界：必须持有 AgentService.mu 且会话已加载；缺失、删除或未加载均拒绝。
func (s *AgentService) gatewaySessionValid(sessionID string) bool {
	trimmed := strings.TrimSpace(sessionID)
	if trimmed == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sessionsLoaded {
		return false
	}
	_, ok := s.sessions[trimmed]
	return ok
}

// findToolSpec 按工具名查找完整注册表记录。
// 使用：权限网关存在性与隐藏判断；边界：包含隐藏工具，调用方不得将其返回给模型或前端。
func (s *AgentService) findToolSpec(name string) (toolSpec, bool) {
	for _, spec := range s.allToolSpecs() {
		if spec.Name == name {
			return spec, true
		}
	}
	return toolSpec{}, false
}

// authorizeToolCall 执行统一网关校验。
// 职责：依次校验身份、会话、工具存在性、高级隐藏、工具组权限、工具权限、依赖、参数与安全限制。
// 使用：Host.Call、Host.invokeTool 与直接调用保护；边界：任何失败返回标准结构化 JSON，不进入 Handler 执行。
func (s *AgentService) authorizeToolCall(ctx context.Context, name string, arguments json.RawMessage) toolAuthorizationDecision {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return toolAuthorizationDecision{Content: toolUnavailableJSON(), Code: agentConstant.ToolErrorCodeToolUnavailable, Reason: "empty_tool_name"}
	}
	_, valid := gatewayUserID()
	if !valid {
		return toolAuthorizationDecision{Content: permissionDeniedForUnknownJSON(), Code: agentConstant.ToolErrorCodePermissionDenied, Reason: "invalid_identity"}
	}
	sessionID := agentMCP.AgentSessionIDFromContext(ctx)
	owner, _ := gameOwnerIdentity()
	delegated, allowed := s.delegatedPermission(ctx, owner, trimmedName, arguments)
	if (delegated && !allowed) || (!delegated && !s.gatewaySessionValid(sessionID)) {
		return toolAuthorizationDecision{Content: permissionDeniedForUnknownJSON(), Code: agentConstant.ToolErrorCodePermissionDenied, Reason: "invalid_session"}
	}
	spec, exists := s.findToolSpec(trimmedName)
	if !exists {
		return toolAuthorizationDecision{Content: toolUnavailableJSON(), Code: agentConstant.ToolErrorCodeToolUnavailable, Reason: "tool_not_found"}
	}
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		return toolAuthorizationDecision{
			Allowed: false, Content: permissionDeniedJSON(spec), Code: agentConstant.ToolErrorCodePermissionDenied,
			Reason: "visibility_config_error", Spec: spec, HasSpec: true,
		}
	}
	if snapshot.isHidden(spec) {
		return toolAuthorizationDecision{
			Allowed: false, Content: toolUnavailableJSON(), Code: agentConstant.ToolErrorCodeToolUnavailable,
			Reason: snapshot.hiddenReason(spec), Spec: spec, HasSpec: true,
		}
	}
	if !s.groupPermissionEnabled(spec.Group) {
		return toolAuthorizationDecision{
			Allowed: false, Content: permissionDeniedJSON(spec), Code: agentConstant.ToolErrorCodePermissionDenied,
			Reason: "group_permission_denied", Spec: spec, HasSpec: true,
		}
	}
	if !s.domainPermissionEnabled(spec.Domain) {
		return toolAuthorizationDecision{
			Allowed: false, Content: permissionDeniedJSON(spec), Code: agentConstant.ToolErrorCodePermissionDenied,
			Reason: "tool_permission_denied", Spec: spec, HasSpec: true,
		}
	}
	for _, dependency := range spec.Dependencies {
		dependencySpec, ok := s.findToolSpec(dependency)
		if !ok {
			return toolAuthorizationDecision{
				Allowed: false, Content: permissionDeniedJSON(spec), Code: agentConstant.ToolErrorCodePermissionDenied,
				Reason: "dependency_unavailable", Spec: spec, HasSpec: true,
			}
		}
		if snapshot.isHidden(dependencySpec) || !s.isToolExecutable(dependencySpec) {
			return toolAuthorizationDecision{
				Allowed: false, Content: permissionDeniedJSON(spec), Code: agentConstant.ToolErrorCodePermissionDenied,
				Reason: "dependency_permission_denied", Spec: spec, HasSpec: true,
			}
		}
	}
	if err := validateGatewayArguments(spec, arguments); err != nil {
		return toolAuthorizationDecision{
			Allowed: false, Content: invalidArgumentsJSON(), Code: agentConstant.ToolErrorCodeInvalidArguments,
			Reason: "invalid_arguments", Spec: spec, HasSpec: true,
		}
	}
	return toolAuthorizationDecision{Allowed: true, Spec: spec, HasSpec: true}
}

// describeDenyReason 生成供内部审计使用的权限拒绝原因标识。
// 使用：会话调度记录工具结果日志；边界：原因标识仅写入后端日志，不返回模型或前端，不包含隐藏工具名称。
func (s *AgentService) describeDenyReason(code string, spec toolSpec, hasSpec bool, snapshot visibilitySnapshot, snapshotErr error) string {
	if code == agentConstant.ToolErrorCodeToolUnavailable {
		if !hasSpec {
			return "tool_not_found"
		}
		if snapshotErr != nil {
			return "visibility_config_error"
		}
		if reason := snapshot.hiddenReason(spec); reason != "" {
			return reason
		}
		return "tool_unavailable"
	}
	if !hasSpec {
		return "invalid_session_or_identity"
	}
	if snapshotErr != nil {
		return "visibility_config_error"
	}
	if snapshot.isHidden(spec) {
		return snapshot.hiddenReason(spec)
	}
	if !s.groupPermissionEnabled(spec.Group) {
		return "group_permission_denied"
	}
	if !s.domainPermissionEnabled(spec.Domain) {
		return "tool_permission_denied"
	}
	for _, dependency := range spec.Dependencies {
		dependencySpec, exists := s.findToolSpec(dependency)
		if !exists || snapshot.isHidden(dependencySpec) || !s.isToolExecutable(dependencySpec) {
			return "dependency_permission_denied"
		}
	}
	if strings.TrimSpace(spec.Name) == "" {
		return "empty_tool_name"
	}
	return "permission_denied"
}

// authorizeMCPToolCall 提供给 helper/agent/mcp.Host 的权限网关回调。
// 使用：HostOptions.Authorize；边界：只返回网关结果，不修改会话或工具目录。
func (s *AgentService) authorizeMCPToolCall(ctx context.Context, name string, arguments json.RawMessage) agentMCP.ToolAuthorization {
	decision := s.authorizeToolCall(ctx, name, arguments)
	return agentMCP.ToolAuthorization{
		Allowed: decision.Allowed,
		Content: decision.Content,
		Code:    decision.Code,
		Reason:  decision.Reason,
	}
}
