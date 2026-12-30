package gamebridge

// 文件职责：安全发布与回收回环端点，接收游戏反连。
// 使用：仅由常驻管理器持有。边界：无法确认失效的外部端点一律保留。

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// endpointPath 职责：定位插件约定的端点；使用：默认管理器；边界：拒绝相对目录。
func endpointPath() (string, error) {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		return "", errors.New("无法定位 LOCALAPPDATA 游戏桥目录")
	}
	return filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json"), nil
}

// publishEndpoint 职责：独占创建本机端点文件并返回已打开句柄。
// 使用：openEndpoint 发布监听端口；边界：仅在探测确认现有端点无监听时安全清理残留，不覆盖正在使用的桥接程序。
func publishEndpoint(path string) (*os.File, error) {
	for attempt := 0; attempt < 3; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if err := removeStaleEndpoint(path); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("游戏桥端点正在被其他桥接程序占用，请稍后重试：%s", path)
}

// removeStaleEndpoint 职责：检查已存在的端点文件，并只删除确认无监听者的残留端点。
// 使用：publishEndpoint 遇到独占创建冲突时调用；边界：端口仍在监听、内容无效或文件身份变化时返回错误且不删除文件。
func removeStaleEndpoint(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("无法读取现有游戏桥端点 %s：%w", path, err)
	}
	owner, statErr := f.Stat()
	data, readErr := io.ReadAll(io.LimitReader(f, 1025))
	closeErr := f.Close()
	if err := errors.Join(statErr, readErr, closeErr); err != nil {
		return fmt.Errorf("无法读取现有游戏桥端点 %s：%w", path, err)
	}
	if owner == nil || !owner.Mode().IsRegular() || len(data) > 1024 {
		return fmt.Errorf("现有游戏桥端点不是有效文件，请确认其他桥接脚本已退出后手动清理：%s", path)
	}
	var endpoint struct {
		Port int `json:"port"`
	}
	if err := json.Unmarshal(data, &endpoint); err != nil || endpoint.Port < 1 || endpoint.Port > 65535 {
		return fmt.Errorf("无法识别现有游戏桥端点内容，请确认其他桥接脚本已退出后清理：%s", path)
	}
	// TCP 探测失败也可能是防火墙或超时。只有能独占同一端口才把残留文件判作失效。
	if endpointPortListening(endpoint.Port) {
		return liveEndpointError(path, endpoint.Port)
	}
	probe, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", endpoint.Port))
	if err != nil {
		return fmt.Errorf("无法确认游戏桥端口 %d 空闲，请稍后复查：%w", endpoint.Port, err)
	}
	defer probe.Close()
	// 删除前复核文件身份与内容，避免误删其他桥接程序刚写入的活动端点。
	current, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("无法核对现有游戏桥端点 %s：%w", path, err)
	}
	if !os.SameFile(owner, current) {
		return fmt.Errorf("游戏桥端点正在被其他程序更新，请稍后重试：%s", path)
	}
	currentData, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("无法核对现有游戏桥端点 %s：%w", path, err)
	}
	if !bytes.Equal(currentData, data) {
		return fmt.Errorf("游戏桥端点正在被其他程序更新，请稍后重试：%s", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("清理失效游戏桥端点失败 %s：%w", path, err)
	}
	return nil
}

// endpointPortListening 职责：探测端点声明的本机回环端口是否仍在监听。
// 使用：判断现有端点是否仍有程序使用；边界：只做短超时 TCP 连接探测，不发送协议数据。
func endpointPortListening(port int) bool {
	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// liveEndpointError 职责：构造端点被活动程序占用时的提示，并识别存活的 bridge_cli 守护进程元数据。
// 使用：removeStaleEndpoint 探测到端口仍在监听时返回；边界：只读取同目录 cli_daemon.json 做提示，不停止或修改其他进程。
func liveEndpointError(path string, port int) error {
	base := fmt.Errorf("游戏桥端点已被其他桥接程序占用（端口 %d 正在监听），请先退出其他桥接脚本或等待端点释放：%s", port, path)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "cli_daemon.json"))
	if err != nil {
		return base
	}
	var meta struct {
		PID        int `json:"pid"`
		CtrlPort   int `json:"ctrlPort"`
		BridgePort int `json:"bridgePort"`
	}
	if json.Unmarshal(raw, &meta) != nil || meta.PID <= 0 || meta.BridgePort != port || meta.CtrlPort < 1 || meta.CtrlPort > 65535 || !endpointPortListening(meta.CtrlPort) {
		return base
	}
	return fmt.Errorf("游戏桥端点已存在且检测到独立 bridge_cli 守护进程正在运行（PID %d，游戏端口 %d，控制端口 %d），请先停止该守护进程或等待端点释放：%s", meta.PID, port, meta.CtrlPort, path)
}

// endpoint 职责：持有本进程的独占发布凭据和监听器；使用：断线允许同端口反连；边界：同一时刻只移交一条连接。
type endpoint struct {
	path     string
	owner    os.FileInfo
	body     []byte
	server   *http.Server
	incoming chan *websocket.Conn
	failed   chan error
	closed   chan struct{}
	busy     atomic.Bool
}

// openEndpoint 职责：在 IPv4 回环发布随机端口；使用：探测游戏启动后调用；边界：冲突时立即归还新监听器。
// 逻辑流：先监听，再独占创建文件，最后启动只接收本机插件的 HTTP 服务。
func openEndpoint() (*endpoint, error) {
	path, err := endpointPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	e := &endpoint{path: path, body: []byte(fmt.Sprintf(`{"port":%d}`, ln.Addr().(*net.TCPAddr).Port)), incoming: make(chan *websocket.Conn), failed: make(chan error, 1), closed: make(chan struct{})}
	f, err := publishEndpoint(path)
	if err != nil {
		ln.Close()
		return nil, err
	}
	owner, statErr := f.Stat()
	e.owner = owner
	_, writeErr := f.Write(e.body)
	if err = errors.Join(statErr, writeErr, f.Close()); err != nil {
		ln.Close()
		e.removeOwned()
		return nil, err
	}
	e.server = &http.Server{ReadHeaderTimeout: 3 * time.Second, Handler: http.HandlerFunc(e.accept)}
	go func() { e.failed <- e.server.Serve(ln); close(e.failed) }()
	return e, nil
}

// accept 职责：验证反连入口并移交连接；使用：HTTP 升级；边界：拒绝浏览器来源和重复连接，退出时关闭未移交的连接。
func (e *endpoint) accept(w http.ResponseWriter, r *http.Request) {
	if r.RequestURI != "/bridge" || r.Header.Values("Origin") != nil {
		http.Error(w, "仅接受本地游戏插件", http.StatusForbidden)
		return
	}
	if !e.busy.CompareAndSwap(false, true) {
		http.Error(w, "游戏桥已连接", http.StatusConflict)
		return
	}
	var upgrader websocket.Upgrader
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		e.busy.Store(false)
		return
	}
	conn.SetReadLimit(256 << 10)
	select {
	case e.incoming <- conn:
	case <-e.closed:
		conn.Close()
	}
}

// ownsFile 职责：校对文件身份和内容；使用：等待复检及退出清理；边界：文件被替换或原地改写时放弃所有权。
func (e *endpoint) ownsFile() bool {
	info, err := os.Lstat(e.path)
	if err != nil || e.owner == nil || !os.SameFile(e.owner, info) || info.Size() != int64(len(e.body)) {
		return false
	}
	data, err := os.ReadFile(e.path)
	return err == nil && bytes.Equal(data, e.body)
}

// removeOwned 职责：回收本次发布；使用：关闭或发布失败；边界：不清理外部程序的文件。
func (e *endpoint) removeOwned() {
	if e.ownsFile() {
		_ = os.Remove(e.path)
	}
}

// close 职责：释放一次端点租用；使用：仅由监听生命周期所有者调用一次；边界：已升级的连接由接收者关闭。
func (e *endpoint) close() {
	close(e.closed)
	e.removeOwned()
	_ = e.server.Close()
	<-e.failed
}
