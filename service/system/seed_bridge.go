package system

// 文件职责：实现 Go 到前端的种子计算桥接服务，管理请求号、事件派发、进度回传、完成/失败/取消与关闭清理。
// 使用：service/agent/tools_seed.go 通过 SeedService.Execute 在后台任务中调用前端 WASM Worker。
// 边界：只转发受限 JSON 载荷，不解析星图业务、不访问文件/数据库；前端未就绪或回调失效时返回明确错误。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	// seedBridgeMaxPayloadBytes 职责：限制桥接请求/进度载荷大小；使用：Execute/ReportProgress 校验；边界：防止异常大对象穿过事件层。
	seedBridgeMaxPayloadBytes = 64 * 1024
	// seedBridgeMaxResultBytes 职责：限制前端回传结果大小；使用：Complete 校验；边界：仅作传输保护，不再做 16 KiB 模型预算裁剪。
	seedBridgeMaxResultBytes = 4 * 1024 * 1024
	// seedBridgeCancelResultTimeout 限制搜索取消后的回包等待；前端断开时也能收尾。
	seedBridgeCancelResultTimeout = 2 * time.Minute
	// seedBridgeOperationSearch 职责：种子区间搜索桥接操作名；使用：前端桥接分派；边界：与前端 seedSearch 一致。
	seedBridgeOperationSearch = "seedSearch"
	// seedBridgeOperationQuery 职责：种子星系查询桥接操作名；使用：前端桥接分派；边界：与前端 seedQuery 一致。
	seedBridgeOperationQuery = "seedQuery"
)

// seedBridgeEventRequest 描述前端收到的桥接请求载荷。
type seedBridgeEventRequest struct {
	ProtocolVersion int    `json:"protocolVersion"`
	RequestID       string `json:"requestId"`
	Operation       string `json:"operation"`
	Payload         string `json:"payload"`
	// CancelRequested 让排队期间已取消的搜索直接回传空结果，不启动扫描。
	CancelRequested bool `json:"cancelRequested,omitempty"`
}

// seedBridgeEventCancel 描述前端收到的取消事件载荷。
type seedBridgeEventCancel struct {
	RequestID string `json:"requestId"`
}

type seedBridgeOutcome struct {
	result json.RawMessage
	err    error
}

type seedBridgePending struct {
	operation string
	progress  func(json.RawMessage)
	done      chan seedBridgeOutcome
}

// SeedService 负责 Go 与前端种子计算 Worker 之间的单请求桥接。
// 职责：分配请求号、发送 Wails 请求事件、等待前端回调并按上下文取消；边界：保存挂起表，不持有任务业务状态。
type SeedService struct {
	mu      sync.Mutex
	pending map[string]*seedBridgePending
	seq     atomic.Uint64
}

func (s *SeedService) ensurePendingLocked() {
	if s.pending == nil {
		s.pending = make(map[string]*seedBridgePending)
	}
}

func validSeedBridgeOperation(operation string) bool {
	return operation == seedBridgeOperationSearch || operation == seedBridgeOperationQuery
}

// Execute 派发一次种子计算请求并阻塞等待前端回包或上下文取消。
// 使用：Agent 任务 goroutine；边界：区间搜索取消后限时接收部分结果，单种子查询立即取消。
func (s *SeedService) Execute(ctx context.Context, operation string, payload json.RawMessage, progress func(json.RawMessage)) (json.RawMessage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !validSeedBridgeOperation(operation) {
		return nil, errors.New("不支持的种子计算操作")
	}
	if len(payload) == 0 || len(payload) > seedBridgeMaxPayloadBytes || !json.Valid(payload) {
		return nil, errors.New("种子计算请求载荷无效或超过上限")
	}
	if core.GLOBAL.RuntimeContext == nil {
		return nil, errors.New("桌面界面尚未就绪，无法执行种子计算")
	}
	requestID := fmt.Sprintf("seed_req_%d_%d", time.Now().UnixMilli(), s.seq.Add(1))
	pending := &seedBridgePending{operation: operation, progress: progress, done: make(chan seedBridgeOutcome, 1)}
	s.mu.Lock()
	s.ensurePendingLocked()
	s.pending[requestID] = pending
	s.mu.Unlock()
	defer s.removePending(requestID, pending)
	request := seedBridgeEventRequest{
		ProtocolVersion: systemConstant.SeedBridgeProtocolVersion,
		RequestID:       requestID,
		Operation:       operation,
		Payload:         string(payload),
		CancelRequested: operation == seedBridgeOperationSearch && ctx.Err() != nil,
	}
	runtime.EventsEmit(core.GLOBAL.RuntimeContext, systemConstant.SeedBridgeRequestEvent, request)
	select {
	case outcome := <-pending.done:
		return outcome.result, outcome.err
	case <-ctx.Done():
		if !request.CancelRequested && core.GLOBAL.RuntimeContext != nil {
			runtime.EventsEmit(core.GLOBAL.RuntimeContext, systemConstant.SeedBridgeCancelEvent, seedBridgeEventCancel{RequestID: requestID})
		}
		if operation != seedBridgeOperationSearch {
			return nil, ctx.Err()
		}
		timer := time.NewTimer(seedBridgeCancelResultTimeout)
		defer timer.Stop()
		select {
		case outcome := <-pending.done:
			return outcome.result, outcome.err
		case <-timer.C:
			return nil, errors.New("等待部分结果回传超时")
		}
	}
}

func (s *SeedService) removePending(requestID string, expected *seedBridgePending) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.pending[requestID]
	if !ok || (expected != nil && current != expected) {
		return false
	}
	delete(s.pending, requestID)
	return true
}

func (s *SeedService) takePending(requestID string) *seedBridgePending {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.pending[requestID]
	if !ok {
		return nil
	}
	delete(s.pending, requestID)
	return current
}

func (s *SeedService) findPending(requestID string) *seedBridgePending {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending[requestID]
}

// ReportSeedBridgeProgress 接收前端节流上报的任务进度。
// 使用：前端 seed-mcp-bridge 回调；边界：未知请求号的迟到进度静默忽略，非法 JSON 或超限返回错误。
func (s *SeedService) ReportSeedBridgeProgress(requestID string, progressJSON string) error {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return errors.New("requestId 不能为空")
	}
	trimmed := strings.TrimSpace(progressJSON)
	if trimmed == "" || len(trimmed) > seedBridgeMaxPayloadBytes || !json.Valid([]byte(trimmed)) {
		return errors.New("进度载荷无效或超过上限")
	}
	pending := s.findPending(requestID)
	if pending == nil || pending.progress == nil {
		return nil
	}
	pending.progress(json.RawMessage(trimmed))
	return nil
}

// CompleteSeedBridgeRequest 接收前端完成回包并唤醒等待中的任务。
// 使用：前端 seed-mcp-bridge 回调；边界：只接受当前挂起请求一次，结果必须为合法受限 JSON。
func (s *SeedService) CompleteSeedBridgeRequest(requestID string, resultJSON string) error {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return errors.New("requestId 不能为空")
	}
	trimmed := strings.TrimSpace(resultJSON)
	if trimmed == "" || len(trimmed) > seedBridgeMaxResultBytes || !json.Valid([]byte(trimmed)) {
		return errors.New("种子计算结果无效或超过上限")
	}
	pending := s.takePending(requestID)
	if pending == nil {
		return errors.New("种子计算请求不存在或已完成")
	}
	pending.done <- seedBridgeOutcome{result: json.RawMessage(trimmed)}
	return nil
}

// FailSeedBridgeRequest 接收前端失败回包并唤醒等待中的任务。
// 使用：前端 seed-mcp-bridge 回调；边界：错误信息截断到 200 字；未知请求号返回错误。
func (s *SeedService) FailSeedBridgeRequest(requestID string, message string) error {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return errors.New("requestId 不能为空")
	}
	pending := s.takePending(requestID)
	if pending == nil {
		return errors.New("种子计算请求不存在或已完成")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "种子计算失败"
	}
	if runes := []rune(message); len(runes) > 200 {
		message = string(runes[:200])
	}
	pending.done <- seedBridgeOutcome{err: errors.New(message)}
	return nil
}

// Shutdown 应用关闭时终止所有未决桥接请求。
// 使用：app.shutdown；边界：只唤醒 Go 侧等待并通知前端取消，不等待页面回收。
func (s *SeedService) Shutdown() {
	s.mu.Lock()
	pending := s.pending
	s.pending = make(map[string]*seedBridgePending)
	s.mu.Unlock()
	for requestID, item := range pending {
		if core.GLOBAL.RuntimeContext != nil {
			runtime.EventsEmit(core.GLOBAL.RuntimeContext, systemConstant.SeedBridgeCancelEvent, seedBridgeEventCancel{RequestID: requestID})
		}
		item.done <- seedBridgeOutcome{err: errors.New("应用正在关闭，种子任务已取消")}
	}
}
