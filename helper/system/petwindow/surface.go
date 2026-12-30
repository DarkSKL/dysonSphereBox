package petwindow

// 文件职责：为独立 WebView2 保存有界的实时消息批次。
// 使用：外窗协调器投递，STA 线程统一收取。边界：与 Options.Snapshot 完全分离，不接受脚本、工具参数或任意宿主方法名。

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

// SurfaceMessage 职责：传输当前焦点下的一个版本；使用：前端按代次和连续序号归并；边界：数据只允许经过 JSON 编码的业务值。
type SurfaceMessage struct {
	Epoch     uint64          `json:"epoch"`               // 显隐和卡片变更时换代。
	Seq       uint64          `json:"seq"`                 // 当前代次内的连续序号。
	Card      string          `json:"card"`                // 聚焦卡片。
	Kind      string          `json:"kind"`                // 快照、增量或表情。
	SessionID string          `json:"sessionId,omitempty"` // 仅聊天与计划使用。
	Data      json.RawMessage `json:"data"`                // 独立业务载荷。
}

// SurfaceQueue 职责：限制外窗在途消息；使用：每次从空到非空只唤醒一次；边界：溢出由生产者重建新快照，不阻塞调用线程。
type SurfaceQueue struct {
	mu    sync.Mutex
	queue []SurfaceMessage // 一次取走整个批次。
	bytes int              // 当前批次的有效载荷大小。
	ready chan struct{}    // 至多一个待处理唤醒。
}

// NewSurfaceQueue 职责：构造专用邮箱；使用：应用启动；边界：不创建协程和窗口。
func NewSurfaceQueue() *SurfaceQueue { return &SurfaceQueue{ready: make(chan struct{}, 1)} }

// Ready 职责：提供批次通知；使用：STA 的转发协程；边界：通知不承载数据。
func (q *SurfaceQueue) Ready() <-chan struct{} {
	if q == nil {
		return nil
	}
	return q.ready
}

// Offer 职责：非阻塞追加已编码消息；使用：只有外窗显示时投递；边界：每批最多 32 项或 1 MiB，调用后移交载荷所有权。
func (q *SurfaceQueue) Offer(value SurfaceMessage) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queue) >= 32 || q.bytes+len(value.Data) > 1<<20 {
		return false
	}
	q.queue = append(q.queue, value)
	q.bytes += len(value.Data)
	if len(q.queue) == 1 {
		select {
		case q.ready <- struct{}{}:
		default:
		}
	}
	return true
}

// Take 职责：取走当前批次；使用：STA 消息循环和显隐清理；边界：后续编码和 WebView 操作均在锁外。
func (q *SurfaceQueue) Take() []SurfaceMessage {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	batch := q.queue
	q.queue = nil
	q.bytes = 0
	select {
	case <-q.ready:
	default:
	}
	q.mu.Unlock()
	return batch
}

// operationID 职责：限制外窗能提交的游戏操作标识；使用：审批、拒绝和查回；边界：语法通过后仍由主控检查数据库归属。
var operationID = regexp.MustCompile("^[A-Za-z0-9_.-]{1,96}$")

// ValidSurfaceAction 职责：校验白名单动作和值；使用：原生入口和服务路由重复核对；边界：不接受工具名、脚本或前端指定的聊天身份。
func ValidSurfaceAction(action, value string) bool {
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return false
	}
	switch action {
	case "card-focus":
		switch value {
		case "", "brain", "monitor", "notes", "calculator", "encyclopedia", "blueprint":
			return true
		}
	case "chat-send":
		return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= 4000
	case "chat-cancel", "game-stop", "bridge-reconnect":
		return value == ""
	case "action-approve", "action-reject", "action-recover":
		return operationID.MatchString(value)
	case "game-stage":
		return value == "readonly" || value == "approval" || value == "auto" || value == "forbidden"
	case "planning-toggle":
		return value == "true" || value == "false"
	}
	return false
}
