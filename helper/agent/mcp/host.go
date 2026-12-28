package mcp

// 文件职责：封装内置 MCP Server 与 in-memory Client/Host 连接，提供工具注册、清单获取、调用与关闭能力。
// 使用：service/agent 将业务工具注册为 ToolSpec，通过 Host 暴露给模型调用。
// 边界：只做协议适配、panic 保护与错误转换；不包含业务校验、不监听网络端口。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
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
	// Handler 职责：执行工具；使用：tools/call；边界：返回任意可序列化值、TaskResult 或错误。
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

// watchEntry 记录某个任务的监听取消函数与代次，避免旧 goroutine 清理新监听。
type watchEntry struct {
	cancel context.CancelFunc
	id     uint64
}

// Host 持有内置 MCP Server 与已连接的客户端会话。
// 使用：AgentService 延迟初始化并复用；边界：Close 后不可继续调用，不暴露网络传输。
type Host struct {
	// server 职责：内置 MCP Server；使用：注册工具与任务方法；边界：不直接对外暴露。
	server *sdk.Server
	// serverSession 职责：服务端会话；使用：向订阅流推送 notifications/tasks；边界：Close 后失效。
	serverSession *sdk.ServerSession
	// session 职责：in-memory 客户端会话；使用：ListTools/CallTool/GetTask/订阅；边界：Close 后失效。
	session *sdk.ClientSession
	// ctx 职责：Host 生命周期上下文；使用：任务监听与重连；边界：Close 时取消。
	ctx context.Context
	// cancel 职责：取消 Host 生命周期上下文；使用：Close；边界：幂等。
	cancel context.CancelFunc
	// opts 职责：任务扩展开关与回调；使用：协议适配与通知分发；边界：构造后不变。
	opts HostOptions
	// watchMu 职责：保护任务监听与确认等待表；使用：WatchTask/ack/清理；边界：不调用外部业务回调。
	watchMu sync.Mutex
	// watchSeq 职责：监听代次计数；使用：清理旧监听；边界：仅递增。
	watchSeq uint64
	// watchers 职责：任务 ID 到活动监听；使用：幂等订阅与终态取消；边界：随 Close 清理。
	watchers map[string]watchEntry
	// ackWaiters 职责：任务 ID 到 subscriptions/acknowledged 通知通道；使用：订阅建立后对账；边界：每次重连重建。
	ackWaiters map[string]chan struct{}
}

// NewHost 创建 MCP Server、注册工具并通过 in-memory transport 连接客户端。
// 使用：AgentService 首次运行会话或权限变化时调用；边界：连接失败返回错误并释放已建立会话。
func NewHost(ctx context.Context, version string, specs []ToolSpec, options ...HostOptions) (*Host, error) {
	var opts HostOptions
	if len(options) > 0 {
		opts = options[0]
	}
	hostCtx, cancel := context.WithCancel(context.Background())
	h := &Host{
		ctx:        hostCtx,
		cancel:     cancel,
		opts:       opts,
		watchers:   make(map[string]watchEntry),
		ackWaiters: make(map[string]chan struct{}),
	}
	serverOptions := &sdk.ServerOptions{TasksEnabled: opts.TasksEnabled}
	if opts.TasksEnabled {
		serverOptions.GetTaskHandler = func(callCtx context.Context, req *sdk.GetTaskRequest) (*sdk.GetTaskResult, error) {
			if h.opts.Tasks.Get == nil {
				return nil, ErrTaskNotFound
			}
			owner := ""
			if req != nil && req.Session != nil {
				owner = req.Session.OwnerID()
			}
			taskID := ""
			if req != nil && req.Params != nil {
				taskID = req.Params.TaskID
			}
			task, err := h.opts.Tasks.Get(callCtx, owner, taskID)
			if err != nil {
				return nil, mapTaskHandlerError(err, "retrieve")
			}
			return &sdk.GetTaskResult{DetailedTask: task.toSDKDetailed()}, nil
		}
		serverOptions.UpdateTaskHandler = func(callCtx context.Context, req *sdk.UpdateTaskRequest) (*sdk.UpdateTaskResult, error) {
			if h.opts.Tasks.Update == nil {
				return nil, ErrTaskNotFound
			}
			owner := ""
			if req != nil && req.Session != nil {
				owner = req.Session.OwnerID()
			}
			taskID := ""
			var responses map[string]any
			if req != nil && req.Params != nil {
				taskID = req.Params.TaskID
				responses = make(map[string]any, len(req.Params.InputResponses))
				for key := range req.Params.InputResponses {
					responses[key] = struct{}{}
				}
			}
			if err := h.opts.Tasks.Update(callCtx, owner, taskID, responses); err != nil {
				return nil, mapTaskHandlerError(err, "update")
			}
			return &sdk.UpdateTaskResult{}, nil
		}
		serverOptions.CancelTaskHandler = func(callCtx context.Context, req *sdk.CancelTaskRequest) (*sdk.CancelTaskResult, error) {
			if h.opts.Tasks.Cancel == nil {
				return nil, ErrTaskNotFound
			}
			owner := ""
			if req != nil && req.Session != nil {
				owner = req.Session.OwnerID()
			}
			taskID := ""
			if req != nil && req.Params != nil {
				taskID = req.Params.TaskID
			}
			if err := h.opts.Tasks.Cancel(callCtx, owner, taskID); err != nil {
				return nil, mapTaskHandlerError(err, "cancel")
			}
			return &sdk.CancelTaskResult{}, nil
		}
		if opts.Tasks.CanSubscribe != nil {
			serverOptions.TaskSubscriptionFilter = func(callCtx context.Context, session *sdk.ServerSession, taskID string) bool {
				owner := ""
				if session != nil {
					owner = session.OwnerID()
				}
				return h.opts.Tasks.CanSubscribe(callCtx, owner, taskID)
			}
		}
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "DysonSphereBox", Version: version}, serverOptions)
	h.server = server
	for _, spec := range specs {
		current := spec
		annotations := &sdk.ToolAnnotations{ReadOnlyHint: current.ReadOnly}
		if !current.ReadOnly {
			destructive := current.Destructive
			annotations.DestructiveHint = &destructive
		}
		server.AddTool(&sdk.Tool{
			Name:        current.Name,
			Description: current.Description,
			InputSchema: current.InputSchema,
			Annotations: annotations,
		}, func(callCtx context.Context, request *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return h.invokeTool(callCtx, current, request)
		})
	}
	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("连接内置 MCP Server 失败：%w", err)
	}
	clientOptions := &sdk.ClientOptions{}
	if opts.TasksEnabled {
		clientOptions.TasksEnabled = true
		clientOptions.TaskStatusNotificationHandler = func(callCtx context.Context, req *sdk.TaskStatusNotificationRequest) {
			if req == nil || req.Params == nil {
				return
			}
			task := fromSDKDetailed(req.Params.TaskID, req.Params.DetailedTask)
			h.deliverTask(callCtx, task)
		}
		clientOptions.SubscriptionsAcknowledgedHandler = func(_ context.Context, req *sdk.SubscriptionsAcknowledgedNotification) {
			if req == nil || req.Params == nil {
				return
			}
			h.signalTaskAcks(req.Params.Notifications.TaskIDs)
		}
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "DysonSphereBoxAgentHost", Version: version}, clientOptions)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		cancel()
		_ = serverSession.Close()
		return nil, fmt.Errorf("连接内置 MCP Host 失败：%w", err)
	}
	h.serverSession = serverSession
	h.session = session
	return h, nil
}

// invokeTool 在 panic 保护下执行工具并把结果转换为 MCP 结果。
// 使用：每个工具 Handler 统一入口；边界：业务错误与 panic 都转为 isError=true 的中文 JSON，不终止进程。
func (h *Host) invokeTool(ctx context.Context, spec ToolSpec, request *sdk.CallToolRequest) (result *sdk.CallToolResult, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = errorResult(fmt.Sprintf("工具 %s 执行异常：%v", spec.Name, recovered))
			err = nil
		}
	}()
	arguments := json.RawMessage("{}")
	var meta map[string]any
	var ownerID string
	var clientCaps *sdk.ClientCapabilities
	if request != nil {
		if request.Session != nil {
			ownerID = request.Session.OwnerID()
		}
		if request.Params != nil {
			if len(request.Params.Arguments) > 0 {
				arguments = request.Params.Arguments
			}
			if raw := request.Params.GetMeta(); raw != nil {
				meta = raw
			}
		}
		clientCaps = request.ClientCapabilities()
	}
	ctx = withTaskOwnerID(ctx, ownerID)
	ctx = WithAgentToolName(ctx, spec.Name)
	if meta != nil {
		if sessionID, ok := meta[MetaKeyAgentSessionID].(string); ok && sessionID != "" {
			ctx = WithAgentSessionID(ctx, sessionID)
		}
		if groupID, ok := meta[MetaKeyAgentGroupID].(string); ok && groupID != "" {
			ctx = WithAgentGroupID(ctx, groupID)
		}
	}
	// 服务端执行前再次经过统一网关，防止绕过 Host.Call 的协议直连路径执行受限工具。
	if h.opts.Authorize != nil {
		decision := h.opts.Authorize(ctx, spec.Name, arguments)
		if !decision.Allowed {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: decision.Content}}, IsError: true}, nil
		}
	}
	output, callErr := spec.Handler(ctx, arguments)
	if callErr != nil {
		return errorResult(callErr.Error()), nil
	}
	taskResult, isTask := output.(TaskResult)
	if pointerTask, ok := output.(*TaskResult); ok && pointerTask != nil {
		taskResult, isTask = *pointerTask, true
	}
	if isTask {
		if h.opts.TasksEnabled && clientSupportsTasks(clientCaps) && taskResult.Task.TaskID != "" {
			h.WatchTask(taskResult.Task.TaskID)
			sdkTask := taskResult.Task.toSDKDetailed()
			return &sdk.CallToolResult{TaskResult: &sdk.CreateTaskResult{Task: sdkTask.Task}}, nil
		}
		output = taskResult.Fallback
		if output == nil {
			output = taskResult.Task
		}
	}
	payload, marshalErr := json.Marshal(output)
	if marshalErr != nil {
		return errorResult("工具结果序列化失败"), nil
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(payload)}}}, nil
}

// errorResult 构造 MCP 错误工具结果。
// 使用：工具 Handler 返回错误时调用；边界：Content 为包含中文 error 字段的 JSON 文本。
func errorResult(message string) *sdk.CallToolResult {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(payload)}}, IsError: true}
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
	// 所有执行入口先经过统一权限网关，隐藏或受限工具在这里返回标准结构化结果，不进入协议调用。
	if host.opts.Authorize != nil {
		decision := host.opts.Authorize(ctx, name, arguments)
		if !decision.Allowed {
			return decision.Content, true, nil
		}
	}
	params := &sdk.CallToolParams{Name: name, Arguments: arguments}
	meta := sdk.Meta{}
	if sessionID := AgentSessionIDFromContext(ctx); sessionID != "" {
		meta[MetaKeyAgentSessionID] = sessionID
	}
	if groupID := AgentGroupIDFromContext(ctx); groupID != "" {
		meta[MetaKeyAgentGroupID] = groupID
	}
	if len(meta) > 0 {
		params.Meta = meta
	}
	result, err := host.session.CallTool(ctx, params)
	if err != nil {
		return "", true, err
	}
	if result.IsTaskResult() && result.TaskResult != nil {
		taskID := result.TaskResult.TaskID
		host.WatchTask(taskID)
		task := fromSDKDetailed(taskID, sdk.DetailedTask{Task: result.TaskResult.Task})
		return taskHandleJSON(task), false, nil
	}
	var builder []byte
	for _, content := range result.Content {
		if text, ok := content.(*sdk.TextContent); ok {
			builder = append(builder, []byte(text.Text)...)
		}
	}
	return string(builder), result.IsError, nil
}

// WatchTask 为任务建立 subscriptions/listen 长连接并在断线时重连、用 tasks/get 对账。
// 使用：工具返回 CreateTaskResult 或 Host 重建后恢复活动任务订阅；边界：同一任务仅保留一个监听。
func (host *Host) WatchTask(taskID string) {
	if host == nil || host.session == nil || !host.opts.TasksEnabled || taskID == "" {
		return
	}
	if host.ctx.Err() != nil {
		return
	}
	host.watchMu.Lock()
	if _, exists := host.watchers[taskID]; exists {
		host.watchMu.Unlock()
		return
	}
	watchCtx, cancel := context.WithCancel(host.ctx)
	host.watchSeq++
	id := host.watchSeq
	host.watchers[taskID] = watchEntry{cancel: cancel, id: id}
	host.watchMu.Unlock()
	go host.watchTask(watchCtx, taskID, id)
}

// stopWatch 取消并移除指定任务监听。
// 使用：收到终态通知、任务失效或 Host.Close；边界：幂等。
func (host *Host) stopWatch(taskID string) {
	if host == nil || taskID == "" {
		return
	}
	host.watchMu.Lock()
	entry, ok := host.watchers[taskID]
	if ok {
		delete(host.watchers, taskID)
	}
	host.watchMu.Unlock()
	if ok {
		entry.cancel()
	}
}

// watchTask 运行单个任务的监听/重连循环。
// 使用：WatchTask 启动；边界：上下文取消或任务终态后退出，不无限忙循环。
func (host *Host) watchTask(ctx context.Context, taskID string, watchID uint64) {
	defer func() {
		host.watchMu.Lock()
		if entry, ok := host.watchers[taskID]; ok && entry.id == watchID {
			delete(host.watchers, taskID)
		}
		host.watchMu.Unlock()
	}()
	backoff := 100 * time.Millisecond
	const maxBackoff = 5 * time.Second
	for {
		if ctx.Err() != nil || host.ctx.Err() != nil {
			return
		}
		subscriptionCtx, cancelSubscription := context.WithCancel(ctx)
		ackCh := host.registerAckWaiter(taskID)
		errCh := make(chan error, 1)
		go func() {
			errCh <- host.session.SubscribeTaskStatus(subscriptionCtx, taskID)
		}()
		acked := false
		select {
		case <-ctx.Done():
			host.unregisterAckWaiter(taskID, ackCh)
			cancelSubscription()
			return
		case <-ackCh:
			host.unregisterAckWaiter(taskID, ackCh)
			acked = true
			if terminal := host.reconcileTask(ctx, taskID); terminal {
				cancelSubscription()
				return
			}
		case <-errCh:
			host.unregisterAckWaiter(taskID, ackCh)
		}
		if acked {
			select {
			case <-ctx.Done():
				cancelSubscription()
				return
			case <-errCh:
			}
		}
		cancelSubscription()
		if ctx.Err() != nil || host.ctx.Err() != nil {
			return
		}
		if terminal := host.reconcileTask(ctx, taskID); terminal {
			return
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if backoff < maxBackoff {
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

// reconcileTask 通过一次 tasks/get 对账当前任务状态。
// 使用：订阅确认后或监听断线重连前；边界：终态返回 true 并投递通知；任务不存在返回 true 停止监听。
func (host *Host) reconcileTask(ctx context.Context, taskID string) bool {
	if host == nil || host.session == nil {
		return true
	}
	result, err := host.session.GetTask(ctx, &sdk.GetTaskParams{TaskID: taskID})
	if err != nil {
		var wireErr *jsonrpc.Error
		if errors.As(err, &wireErr) && wireErr.Code == jsonrpc.CodeInvalidParams {
			return true
		}
		return false
	}
	if result == nil {
		return false
	}
	task := fromSDKDetailed(taskID, result.DetailedTask)
	host.deliverTask(ctx, task)
	return isTerminalTaskStatus(task.Status)
}

// deliverTask 将任务状态交给业务回调，并在终态时停止监听。
// 使用：客户端 notifications/tasks 处理与 tasks/get 对账；边界：回调异常不终止进程。
func (host *Host) deliverTask(ctx context.Context, task TaskDetailed) {
	if host == nil || task.TaskID == "" {
		return
	}
	if isTerminalTaskStatus(task.Status) {
		host.stopWatch(task.TaskID)
	}
	if host.opts.Tasks.OnNotification != nil {
		func() {
			defer func() { _ = recover() }()
			host.opts.Tasks.OnNotification(ctx, task)
		}()
	}
}

func isTerminalTaskStatus(status string) bool {
	return status == TaskCompleted || status == TaskFailed || status == TaskCancelled
}

// NotifyTask 通过服务端订阅流向订阅了 taskID 的监听流推送 notifications/tasks。
// 使用：AgentService 在任务状态变化时调用；边界：无订阅者时静默跳过，不携带完整蓝图文本。
func (host *Host) NotifyTask(ctx context.Context, taskID string, task TaskDetailed) error {
	if host == nil || host.serverSession == nil || !host.opts.TasksEnabled || taskID == "" {
		return nil
	}
	normalized := task
	normalized.TaskID = taskID
	return host.serverSession.NotifyTask(ctx, taskID, normalized.toSDKDetailedPointer())
}

// NotifyTaskWithDetailed 的辅助转换方法，避免调用方持有 SDK 指针。
// 使用：Host.NotifyTask；边界：返回独立副本。
func (task TaskDetailed) toSDKDetailedPointer() *sdk.DetailedTask {
	detailed := task.toSDKDetailed()
	return &detailed
}

// registerAckWaiter 注册等待指定任务订阅确认的通道。
// 使用：watchTask；边界：同一任务同时只保留一个等待通道。
func (host *Host) registerAckWaiter(taskID string) chan struct{} {
	ch := make(chan struct{}, 1)
	host.watchMu.Lock()
	host.ackWaiters[taskID] = ch
	host.watchMu.Unlock()
	return ch
}

func (host *Host) unregisterAckWaiter(taskID string, ch chan struct{}) {
	host.watchMu.Lock()
	if current, ok := host.ackWaiters[taskID]; ok && current == ch {
		delete(host.ackWaiters, taskID)
	}
	host.watchMu.Unlock()
}

func (host *Host) signalTaskAcks(taskIDs []string) {
	if len(taskIDs) == 0 {
		return
	}
	host.watchMu.Lock()
	channels := make([]chan struct{}, 0, len(taskIDs))
	for _, taskID := range taskIDs {
		if ch, ok := host.ackWaiters[taskID]; ok {
			channels = append(channels, ch)
		}
	}
	host.watchMu.Unlock()
	for _, ch := range channels {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Close 关闭客户端会话与任务监听。
// 使用：应用退出或重建 Host 时调用；边界：失败只返回错误，不阻塞调用方清理流程。
func (host *Host) Close() error {
	if host == nil {
		return nil
	}
	if host.cancel != nil {
		host.cancel()
	}
	host.watchMu.Lock()
	entries := make([]watchEntry, 0, len(host.watchers))
	for _, entry := range host.watchers {
		entries = append(entries, entry)
	}
	host.watchers = make(map[string]watchEntry)
	host.ackWaiters = make(map[string]chan struct{})
	host.watchMu.Unlock()
	for _, entry := range entries {
		entry.cancel()
	}
	var firstErr error
	if host.session != nil {
		if err := host.session.Close(); err != nil {
			firstErr = err
		}
	}
	if host.serverSession != nil {
		if err := host.serverSession.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
