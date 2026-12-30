package forward

// 文件职责：转发本地 TCP 连接和 UDP 数据报。
// 使用：LocalForwarder.Open 启动收包，Close 终止会话。
// 边界：仅复用已建立的房间链路，保持队列上界和原有重连策略。

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	mpConstant "DysonSphereBox/constant/multiplayer"
	"github.com/libp2p/go-libp2p/core/network"
)

// acceptTCP 接收游戏 TCP 连接并转发。
func (forwarder *LocalForwarder) acceptTCP(listener *net.TCPListener, index int, offset int) {
	for {
		conn, err := listener.AcceptTCP()
		if err != nil {
			return
		}
		if !forwarder.usable() {
			_ = conn.Close()
			continue
		}
		forwarder.mu.Lock()
		if forwarder.closed {
			forwarder.mu.Unlock()
			_ = conn.Close()
			return
		}
		forwarder.tcp[conn] = nil
		forwarder.mu.Unlock()
		go func() {
			defer func() {
				_ = conn.Close()
				forwarder.mu.Lock()
				delete(forwarder.tcp, conn)
				forwarder.mu.Unlock()
			}()
			started := time.Now()
			header := Header{V: mpConstant.HandshakeVersion, Port: index, Offset: offset}
			stream, status, err := openStream(context.Background(), forwarder.host, forwarder.hostID,
				mpConstant.StreamProtocolTCP, header)
			forwarder.traceOpen(mpConstant.ProtoTCP, header, status, err, started)
			if err != nil {
				_ = conn.Close()
				return
			}
			if forwarder.OnTCPStatus != nil {
				forwarder.OnTCPStatus(status)
			}
			if status != mpConstant.StatusOK {
				_ = stream.Close()
				_ = conn.Close()
				return
			}
			forwarder.pipeGameTCP(stream, conn)
		}()
	}
}

// readUDP 读取游戏 UDP 报文并按来源分配会话。
func (forwarder *LocalForwarder) readUDP(conn *net.UDPConn, index int, offset int) {
	buffer := make([]byte, mpConstant.MaxUDPPayload)
	for {
		size, source, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if forwarder.isClosed() {
				return
			}
			continue
		}
		if !forwarder.usable() {
			continue
		}
		key := strconv.Itoa(index) + "/" + strconv.Itoa(offset) + "/" + source.String()
		forwarder.mu.Lock()
		if forwarder.closed {
			forwarder.mu.Unlock()
			return
		}
		if !forwarder.available || forwarder.closing {
			forwarder.mu.Unlock()
			continue
		}
		session := forwarder.sessions[key]
		if session == nil {
			session = newLocalUDPSession(forwarder, conn, source, Header{V: mpConstant.HandshakeVersion,
				Port: index, Offset: offset, SID: newSID()})
			forwarder.sessions[key] = session
			go session.run(func() {
				forwarder.mu.Lock()
				if forwarder.sessions[key] == session {
					delete(forwarder.sessions, key)
				}
				forwarder.mu.Unlock()
			})
		}
		forwarder.mu.Unlock()
		session.push(append([]byte(nil), buffer[:size]...))
	}
}

func (forwarder *LocalForwarder) isClosed() bool {
	forwarder.mu.Lock()
	defer forwarder.mu.Unlock()
	return forwarder.closed
}

// PacketQueue 是 UDP 发送有界队列。
// 职责：超过报文数或字节上限时丢最旧，保持“宁可丢包不要延迟”；使用：成员 UDP 会话；边界：非并发安全，由会话锁保护。
type PacketQueue struct {
	packets  [][]byte
	bytes    int
	maxCount int
	maxBytes int
}

// NewPacketQueue 创建有界队列。
func NewPacketQueue(maxCount, maxBytes int) *PacketQueue {
	return &PacketQueue{maxCount: maxCount, maxBytes: maxBytes}
}

// Push 追加报文，超限时丢最旧，返回丢弃数。
func (queue *PacketQueue) Push(packet []byte) int {
	queue.packets = append(queue.packets, packet)
	queue.bytes += len(packet)
	dropped := 0
	for len(queue.packets) > 1 && (len(queue.packets) > queue.maxCount || queue.bytes > queue.maxBytes) {
		queue.bytes -= len(queue.packets[0])
		queue.packets = queue.packets[1:]
		dropped++
	}
	return dropped
}

// Pop 取出最旧报文。
func (queue *PacketQueue) Pop() ([]byte, bool) {
	if len(queue.packets) == 0 {
		return nil, false
	}
	packet := queue.packets[0]
	queue.packets = queue.packets[1:]
	queue.bytes -= len(packet)
	return packet, true
}

// Len 返回队列报文数。
func (queue *PacketQueue) Len() int { return len(queue.packets) }

// Reset 清空队列。
func (queue *PacketQueue) Reset() { queue.packets, queue.bytes = nil, 0 }

// localUDPSession 是成员侧一个 UDP 会话（一个游戏来源端点）。
// 职责：有界队列写入 stream、stream 回包发回来源；使用：readUDP；边界：空闲 60 秒关闭，stream 断开后可用原 sid 重开。
type localUDPSession struct {
	forwarder *LocalForwarder
	conn      *net.UDPConn
	source    *net.UDPAddr
	header    Header

	mu         sync.Mutex
	queue      *PacketQueue
	stream     network.Stream
	lastActive time.Time
	closed     bool
	signal     chan struct{}
	done       chan struct{}
	openMu     sync.Mutex
}

func newLocalUDPSession(forwarder *LocalForwarder, conn *net.UDPConn, source *net.UDPAddr, header Header) *localUDPSession {
	return &localUDPSession{forwarder: forwarder, conn: conn, source: source, header: header,
		queue: NewPacketQueue(mpConstant.UDPQueuePackets, mpConstant.UDPQueueBytes), lastActive: time.Now(),
		signal: make(chan struct{}, 1), done: make(chan struct{})}
}

// push 入队并唤醒写循环。
func (session *localUDPSession) push(packet []byte) {
	session.mu.Lock()
	session.queue.Push(packet)
	session.lastActive = time.Now()
	session.mu.Unlock()
	select {
	case session.signal <- struct{}{}:
	default:
	}
}

func (session *localUDPSession) idleFor() time.Duration {
	session.mu.Lock()
	defer session.mu.Unlock()
	return time.Since(session.lastActive)
}

// run 是写循环与空闲检测；结束时调用 onDone。
func (session *localUDPSession) run(onDone func()) {
	defer onDone()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-session.done:
			return
		case <-ticker.C:
			if session.idleFor() > mpConstant.UDPIdleTimeout {
				session.close()
				return
			}
			continue
		case <-session.signal:
		}
		for {
			session.mu.Lock()
			packet, ok := session.queue.Pop()
			session.mu.Unlock()
			if !ok {
				break
			}
			stream := session.ensureStream()
			if stream == nil {
				session.mu.Lock()
				session.queue.Reset()
				session.mu.Unlock()
				break
			}
			if err := WritePacket(stream, packet); err != nil {
				session.dropStream(stream)
			}
		}
	}
}

// ensureStream 返回当前 stream，没有时按原 sid 打开。
func (session *localUDPSession) ensureStream() network.Stream {
	session.openMu.Lock()
	defer session.openMu.Unlock()
	session.mu.Lock()
	if session.stream != nil || session.closed {
		stream := session.stream
		session.mu.Unlock()
		return stream
	}
	session.mu.Unlock()
	if !session.forwarder.usable() {
		return nil
	}
	started := time.Now()
	stream, status, err := openStream(context.Background(), session.forwarder.host, session.forwarder.hostID,
		mpConstant.StreamProtocolUDP, session.header)
	session.forwarder.traceOpen(mpConstant.ProtoUDP, session.header, status, err, started)
	if err != nil {
		return nil
	}
	if status != mpConstant.StatusOK {
		_ = stream.Close()
		return nil
	}
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		_ = stream.Reset()
		return nil
	}
	session.stream = stream
	session.mu.Unlock()
	go session.readStream(stream)
	return stream
}

// readStream 把房主回包发回游戏来源端点。
func (session *localUDPSession) readStream(stream network.Stream) {
	for {
		payload, err := ReadPacket(stream)
		if err != nil {
			session.dropStream(stream)
			return
		}
		session.mu.Lock()
		session.lastActive = time.Now()
		session.mu.Unlock()
		_, _ = session.conn.WriteToUDP(payload, session.source)
	}
}

// dropStream 断开 stream（nil 表示断开当前任意 stream）。
func (session *localUDPSession) dropStream(stream network.Stream) {
	session.mu.Lock()
	current := session.stream
	if stream == nil || current == stream {
		session.stream = nil
	}
	session.mu.Unlock()
	if current != nil && (stream == nil || current == stream) {
		_ = current.Reset()
	}
}

// close 关闭会话。
func (session *localUDPSession) close() {
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		return
	}
	session.closed = true
	stream := session.stream
	session.stream = nil
	session.mu.Unlock()
	close(session.done)
	if stream != nil {
		_ = stream.Reset()
	}
}
