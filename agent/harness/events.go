package harness

// 文件职责：分发有界的进程内变更提示。
// 使用：订阅者按主题重读状态。边界：只传不可变标识，慢消费者需在通道关闭时重订并校准。

import "sync"

// Event 职责：指明变更及来源；使用：业务层按 ID 读取最新值；边界：不携带参数、密钥或执行函数。
type Event struct {
	Topic, ID string
	State     string // 事件发生时的短状态，不包含用户正文。
	Version   uint64
}

// EventBus 职责：管理有界订阅；使用：插件和宿主共用；边界：不在发布者协程调用外部代码。
type EventBus struct {
	mu      sync.Mutex
	clients map[chan Event]struct{}
}

// Subscribe 职责：建立独立订阅；使用：调用者退出时注销；边界：重复注销安全。
func (b *EventBus) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	b.mu.Lock()
	if b.clients == nil {
		b.clients = map[chan Event]struct{}{}
	}
	b.clients[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if _, ok := b.clients[ch]; ok {
			delete(b.clients, ch)
			close(ch)
		}
	}
}

// Publish 职责：非阻塞广播；使用：注册变更和业务通知；边界：积压超限显式关闭，绝不阻塞其他消费者。
func (b *EventBus) Publish(event Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.clients {
		select {
		case ch <- event:
		default:
			delete(b.clients, ch)
			close(ch)
		}
	}
}
