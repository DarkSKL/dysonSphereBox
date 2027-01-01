package companion

// 文件职责：装配只读伴随插件并管理事件与模型旁路的生命周期。
// 使用：由 plugins.Build 注入快照和显式槽位。边界：无会话规划依赖，不注册模型工具，不在发布者协程上推理。

import (
	"context"
	"slices"
	"time"

	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
)

// ID 职责：固定插件标识；使用：统一启停；边界：不参与额度选择。
const ID = "companion"

// predictionTimeout 职责：限制单次伴随推理。使用：仅配置了专用模型且主对话正常完成时。边界：超时静默取消，主回复不等待。
const predictionTimeout = 8 * time.Second

// Deps 职责：限制可见数据和调用入口；使用：由宿主按需注入；边界：不存在默认模型借用函数。
type Deps struct {
	Read       func() Signals                                                 // 仅读内存信号。
	Completed  func(sessionID string, revision uint64) (string, string, bool) // 校验轮次并取已完成的问答。
	Configured func() bool                                                    // 明确配置有效才调用轻量模型。
	Borrow     func(context.Context) (llm.Config, func(), error)              // 仅限独立模型。
	Publish    func(State)                                                    // 锁外发布差异。
}

// Plugin 职责：管理单次挂载资源；使用：由 Harness 串行启停；边界：构造时不启动协程。
type Plugin struct {
	Deps
	cancel context.CancelFunc
	done   chan struct{}
}

// New 职责：接收可信依赖；使用：统一装配；边界：不连接数据库或模型。
func New(deps Deps) *Plugin { return &Plugin{Deps: deps} }

// Manifest 职责：声明默认启用的规则旁路；使用：插件设置；边界：启用不意味着授权调用模型。
func (*Plugin) Manifest() harness.PluginMeta {
	return harness.PluginMeta{ID: ID, Name: "球体陪伴", Description: "按游戏和对话状态显示表情，可选独立模型生成后续建议", Category: "companion", DefaultEnabled: true}
}

// Mount 职责：订阅宿主内存事件；使用：首次装配及热启用；边界：不依赖其他插件具体实现。
func (p *Plugin) Mount(parent context.Context, rt *harness.Runtime) error {
	ctx, cancel := context.WithCancel(parent)
	p.cancel, p.done = cancel, make(chan struct{})
	events, stop := rt.Events.Subscribe()
	go p.listen(ctx, rt, events, stop)
	return nil
}

// Unmount 职责：取消在途预测与订阅；使用：禁用和退出；边界：返回后不再发送旧表情。
func (p *Plugin) Unmount(context.Context) error {
	if p.cancel != nil {
		p.cancel()
		<-p.done
		p.cancel = nil
	}
	return nil
}

// listen 职责：在单一事件循环内更新规则态和短时表情；使用：只在信号或一次性计时器到期时唤醒；边界：并发模型数至多一个，不排队消费历史对话。
// 逻辑流：接收状态，撤销过时代次，按需启动一次只读预测，去重后发布，卸载时回收模型。
func (p *Plugin) listen(ctx context.Context, rt *harness.Runtime, events <-chan harness.Event, stop func()) {
	defer close(p.done)
	defer func() { stop() }()
	var event pulse
	var model, last State
	var generation uint64
	var cancel context.CancelFunc
	results := make(chan prediction, 1)
	var expires, approvalDeadline <-chan time.Time
	var until int64
	clear := func() {
		generation++
		if cancel != nil {
			cancel()
		}
		event, model, expires = pulse{}, State{}, nil
	}
	defer func() {
		clear()
		if cancel != nil {
			<-results
		}
		if p.Publish != nil {
			p.Publish(State{Source: "rule", Suggestions: []string{}, UpdatedAt: max(time.Now().UnixMilli(), last.UpdatedAt+1)})
		}
	}()
	for {
		var x Signals
		if p.Read != nil {
			x = p.Read()
		}
		now := time.Now()
		if x.ApprovalUntil != until {
			until = x.ApprovalUntil
			approvalDeadline = nil
			if until > 0 {
				approvalDeadline = time.After(time.Until(time.UnixMilli(until)))
			}
		}
		next := evaluate(x, event, model, now)
		if p.Publish != nil && (next.Expression != last.Expression || next.Hint != last.Hint || next.Source != last.Source || next.SessionID != last.SessionID || !slices.Equal(next.Suggestions, last.Suggestions)) {
			next.UpdatedAt = max(now.UnixMilli(), last.UpdatedAt+1)
			last = next
			next.Suggestions = slices.Clone(next.Suggestions)
			p.Publish(next)
		}
		select {
		case <-ctx.Done():
			return
		case result := <-results:
			cancel()
			cancel = nil
			if result.generation == generation {
				model = result.state
			}
		case <-approvalDeadline:
			approvalDeadline = nil
		case <-expires:
			event = pulse{}
			expires = nil
		case signal, ok := <-events:
			if !ok {
				stop()
				events, stop = rt.Events.Subscribe()
				clear()
				continue
			}
			switch signal.Topic {
			case "chat.focus", "chat.start", "companion.model", "chat.deleted":
				clear()
			case "game.event":
				if signal.ID == "planet_changed" || signal.ID == "tech_unlocked" {
					event = pulse{name: signal.ID, until: time.Now().Add(4 * time.Second)}
					expires = time.After(4 * time.Second)
				}
			case "chat.completed":
				if p.Read != nil && p.Read().SessionID != signal.ID {
					continue
				}
				if event.name != "tech_unlocked" && event.name != "planet_changed" {
					event = pulse{name: "answered", until: time.Now().Add(5 * time.Second)}
					expires = time.After(5 * time.Second)
				}
				if cancel != nil || p.Configured == nil || !p.Configured() || p.Completed == nil || p.Borrow == nil {
					continue
				}
				question, answer, valid := p.Completed(signal.ID, signal.Version)
				if !valid {
					continue
				}
				generation++
				cancel = p.startPrediction(ctx, generation, signal.ID, question, answer, results)
			}
		}
	}
}

// startPrediction 职责：为唯一在途请求设置期限；使用：返回撤销句柄供事件循环抢占；边界：推理结束时始终释放计时器，不依赖消费者再收一次事件。
func (p *Plugin) startPrediction(parent context.Context, generation uint64, id, question, answer string, results chan<- prediction) context.CancelFunc {
	ctx, cancel := context.WithTimeout(parent, predictionTimeout)
	go func() {
		defer cancel()
		results <- prediction{generation: generation, state: p.predict(ctx, id, question, answer)}
	}()
	return cancel
}
