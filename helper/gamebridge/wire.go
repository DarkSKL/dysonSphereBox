package gamebridge

// 文件职责：维护一次 Hello 后的 WebSocket 收发与并发请求配对。
// 使用：常驻管理器与无桌面宿主的兼容调用共用。边界：写锁只覆盖编号、登记和发包，等待 ACK 时不持锁。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// wireIdle 职责：限制无有效入站流量的最长等待；使用：握手后由数据帧和 Pong 续期；边界：不延长单次调用的上下文期限。
const wireIdle = 60 * time.Second

// wirePacket 职责：保留应答信封和原始负载；使用：按类型分别解码目录和业务数据；边界：缺少 code 不视作成功。
type wirePacket struct {
	MsgType     string
	Opcode, Ack int
	Code        *int
	Data        json.RawMessage
	streamID    string // 取自已匹配的请求，避免第三方查询伪造订阅首帧。
}

// pendingReply 职责：记录已发请求的类型和接收者；使用：按 seq 找到 ACK 后再复核 opcode；边界：不信任应答自报的订阅身份。
type pendingReply struct {
	opcode   int
	streamID string
	ch       chan wirePacket
}

// wire 职责：隔离一条连接的序号空间；使用：单读协程分发 ACK 和推送；边界：断线时所有挂起请求失败，不自动重放。
type wire struct {
	skills    bool // Hello 双端确认后才解析 skill。
	telemetry bool // Hello 交集决定，只在读协程启动前写一次。
	conn      *websocket.Conn
	writer    chan struct{} // 可取消的写锁，保证发包顺序与 seq 严格一致。
	seq       int
	mu        sync.Mutex
	pending   map[int]pendingReply
	done      chan struct{}
	readErr   error // 仅在 done 关闭后读取。
	changes   atomic.Uint64
	receive   func(*wire, wirePacket) error // 仅在读协程上更新内存，不等待网络或业务回调。
}

// newWire 职责：构造连接级复用器；使用：每次接收反连后；边界：调用 run 前不创建后台任务。
func newWire(conn *websocket.Conn, receive func(*wire, wirePacket) error) *wire {
	return &wire{conn: conn, writer: make(chan struct{}, 1), pending: make(map[int]pendingReply), done: make(chan struct{}), receive: receive}
}

// run 职责：完成握手并托管读协程及保活；使用：握手成功后进入业务循环；边界：取消或返回时关闭套接字并回收所有后台协程。
func (w *wire) run(ctx context.Context, work func() error) error {
	stop := context.AfterFunc(ctx, func() { _ = w.conn.Close() })
	defer stop()
	defer w.conn.Close()
	deadline := time.Now().Add(5 * time.Second)
	_ = w.conn.SetReadDeadline(deadline)
	_ = w.conn.SetWriteDeadline(deadline)
	if err := w.hello(); err != nil {
		return err
	}
	if err := w.renewReadDeadline(); err != nil {
		return err
	}
	w.conn.SetPongHandler(func(string) error { return w.renewReadDeadline() })
	go func() {
		w.readErr = w.readLoop()
		close(w.done)
		_ = w.conn.Close()
	}()
	keepDone := make(chan struct{})
	go func() {
		defer close(keepDone)
		ticker := time.NewTicker(wireIdle / 3)
		defer ticker.Stop()
		for {
			select {
			case <-w.done:
				return
			case <-ticker.C:
				if w.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)) != nil {
					_ = w.conn.Close()
					return
				}
			}
		}
	}()
	defer func() { _ = w.conn.Close(); <-w.done; <-keepDone }()
	return work()
}

// renewReadDeadline 职责：按最近的有效流量延长读期限；使用：握手、Pong 与业务帧；边界：仅由握手阶段或唯一读协程调用。
func (w *wire) renewReadDeadline() error {
	return w.conn.SetReadDeadline(time.Now().Add(wireIdle))
}

// readLoop 职责：串行读取并按线上顺序应用推送；使用：握手后唯一读取者；边界：已取消的请求允许迟到，坏包或类型错配绝不唤醒其他请求。
func (w *wire) readLoop() error {
	for {
		var p wirePacket
		if err := readPacket(w.conn, &p); err != nil {
			return err
		}
		if err := w.renewReadDeadline(); err != nil {
			return err
		}
		switch p.MsgType {
		case "push":
			if p.Opcode == 6 {
				w.changes.Add(1)
			}
			if w.receive != nil {
				if err := w.receive(w, p); err != nil {
					return err
				}
			}
		case "ack":
			if p.Ack <= 0 || p.Code == nil {
				return errors.New("游戏桥应答信封无效")
			}
			w.mu.Lock()
			pending, ok := w.pending[p.Ack]
			delete(w.pending, p.Ack)
			w.mu.Unlock()
			if !ok {
				continue
			}
			if pending.opcode != p.Opcode {
				return errors.New("游戏桥应答类型不匹配")
			}
			p.streamID = pending.streamID
			if w.receive != nil && *p.Code == 0 && (p.Opcode == 3 || (p.Opcode >= 2000 && p.streamID != "")) {
				if err := w.receive(w, p); err != nil {
					return err
				}
			}
			pending.ch <- p
		default:
			return errors.New("游戏桥握手后收到未知消息类型")
		}
	}
}

// sendGuard 职责：把最终控制权检查包裹在真实写操作外；使用：契约及代次复核；边界：回调必须在当前调用栈至多发送一次。
type sendGuard func(send func() error) error

// exchange 职责：并发收发一对请求与回执；使用：目录分页与业务调用；边界：上下文取消只注销本条请求，网络写失败才关闭整条连接。
// 逻辑流：取得写权后分配序号，登记有缓冲的等待槽，写出后立即让出写权，按 ACK、断线或取消收尾。
func (w *wire) exchange(ctx context.Context, opcode int, data map[string]any, guard sendGuard) (wirePacket, error) {
	var zero wirePacket
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case <-w.done:
		return zero, w.readErr
	case w.writer <- struct{}{}:
	}
	ch := make(chan wirePacket, 1)
	var seq int
	defer func() {
		if seq != 0 {
			w.mu.Lock()
			delete(w.pending, seq)
			w.mu.Unlock()
		}
	}()
	err := func() error {
		defer func() { <-w.writer }()
		if err := ctx.Err(); err != nil {
			return err
		}
		if w.seq >= 1<<31-1 {
			w.conn.Close()
			return errors.New("游戏桥请求序号已耗尽")
		}
		w.seq++
		seq = w.seq
		body, err := json.Marshal(map[string]any{"msgType": "seq", "opcode": opcode, "seq": seq, "data": data})
		if err != nil {
			return err
		}
		if len(body) > 256<<10 {
			return errors.New("游戏桥请求超过 256 KiB")
		}
		w.mu.Lock()
		streamID, _ := data["subscriptionId"].(string)
		w.pending[seq] = pendingReply{opcode: opcode, streamID: streamID, ch: ch}
		w.mu.Unlock()
		sent := false
		write := func() error {
			if sent {
				return errors.New("禁止重复发送游戏桥请求")
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			select {
			case <-w.done:
				return w.readErr
			default:
			}
			sent = true
			deadline, _ := ctx.Deadline()
			if limit := time.Now().Add(time.Second); limit.Before(deadline) {
				deadline = limit
			}
			_ = w.conn.SetWriteDeadline(deadline)
			if err := w.conn.WriteMessage(websocket.TextMessage, body); err != nil {
				_ = w.conn.Close()
				return err
			}
			return nil
		}
		if guard == nil {
			return write()
		}
		if err := guard(write); err != nil {
			return err
		}
		if !sent {
			return errors.New("游戏桥请求未获提交许可")
		}
		return nil
	}()
	if err != nil {
		return zero, err
	}
	var p wirePacket
	select {
	case p = <-ch:
	case <-ctx.Done():
		return zero, ctx.Err()
	case <-w.done:
		// 对端可以在 ACK 后立即关闭。优先消费已经配对的最后一帧。
		select {
		case p = <-ch:
		default:
			return zero, w.readErr
		}
	}
	if p.Opcode != opcode || p.Ack != seq {
		return zero, errors.New("游戏桥应答与请求不匹配")
	}
	return p, nil
}

// request 职责：解码业务回执；使用：查询、预演、订阅与执行；边界：拒绝非零协议错误码。
func (w *wire) request(ctx context.Context, opcode int, data map[string]any, guard sendGuard) (map[string]any, error) {
	p, err := w.exchange(ctx, opcode, data, guard)
	if err != nil {
		return nil, err
	}
	return p.result()
}

// result 职责：解码已配对的业务应答；使用：读协程和请求共用；边界：只处理已校验信封的 ACK。
func (p wirePacket) result() (map[string]any, error) {
	if *p.Code != 0 {
		return nil, &ReplyError{Opcode: p.Opcode, Code: *p.Code, Data: p.Data, message: fmt.Sprintf("游戏拒绝操作，错误码 %d：%s", *p.Code, p.Data)}
	}
	var result map[string]any
	decoder := json.NewDecoder(bytes.NewReader(p.Data))
	if p.Opcode == 5 || p.Opcode >= 2000 {
		decoder.UseNumber()
	}
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("游戏桥返回空对象")
	}
	return result, nil
}
