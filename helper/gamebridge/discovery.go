package gamebridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gorilla/websocket"
)

// Discover 职责：按插件约定发布本机端点并等候反向连接。
// 使用：服务传入带期限的上下文。边界：不覆盖正在使用的桥接程序，仅清理确认无人监听的残留端点。
func Discover(ctx context.Context) (Catalog, error) {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		return Catalog{}, errors.New("无法定位 LOCALAPPDATA 游戏桥目录")
	}
	return listen(ctx, filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json"))
}

// listen 为一次目录查询独占端点，结束时只回收自己发布的文件和连接。
func listen(ctx context.Context, path string) (Catalog, error) {
	return withConnection(ctx, path, func(conn *websocket.Conn) (Catalog, error) { return readCatalog(conn) })
}

// publishEndpoint 职责：独占创建本机端点文件并返回已打开句柄。
// 使用：withConnection 发布监听端口；边界：仅在探测确认现有端点无监听时安全清理残留，不覆盖正在使用的桥接程序。
func publishEndpoint(path string, body []byte) (*os.File, error) {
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
	if endpointPortListening(endpoint.Port) {
		return liveEndpointError(path, endpoint.Port)
	}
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
	base := fmt.Errorf("游戏桥端点已被其他桥接程序占用（端口 %d 正在监听），请先退出其他桥接脚本或等待当前查询结束：%s", port, path)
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
	return fmt.Errorf("游戏桥端点已存在且检测到独立 bridge_cli 守护进程正在运行（PID %d，游戏端口 %d，控制端口 %d），请先停止该守护进程或等待当前查询结束：%s", meta.PID, port, meta.CtrlPort, path)
}

// withConnection 职责：独占发布本机 WebSocket 端点并转交唯一游戏连接。
// 使用：目录发现、世界观测与动作流程共用；边界：退出时只回收自己发布且未被改写的端点。
func withConnection[T any](ctx context.Context, path string, run func(*websocket.Conn) (T, error)) (T, error) {
	var zero T
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return zero, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return zero, err
	}
	defer ln.Close()
	body := []byte(fmt.Sprintf(`{"port":%d}`, ln.Addr().(*net.TCPAddr).Port))
	f, err := publishEndpoint(path, body)
	if err != nil {
		return zero, err
	}
	owner, statErr := f.Stat()
	_, writeErr := f.Write(body)
	closeErr := f.Close()
	defer func() {
		if info, err := os.Lstat(path); err == nil && owner != nil && os.SameFile(owner, info) {
			if data, err := os.ReadFile(path); err == nil && bytes.Equal(data, body) {
				_ = os.Remove(path)
			}
		}
	}()
	if err := errors.Join(statErr, writeErr, closeErr); err != nil {
		return zero, err
	}

	connected := make(chan *websocket.Conn)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/bridge" || r.Header.Values("Origin") != nil {
			http.Error(w, "仅接受本地游戏插件", http.StatusForbidden)
			return
		}
		var upgrader websocket.Upgrader
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		select {
		case connected <- conn:
		case <-ctx.Done():
			conn.Close()
		}
	})}
	defer server.Close()
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(ln) }()
	select {
	case err := <-failed:
		return zero, err
	case <-ctx.Done():
		return zero, fmt.Errorf("等待游戏连接失败，请确认游戏和 Bridge 插件已启动：%w", ctx.Err())
	case conn := <-connected:
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		conn.SetReadLimit(256 << 10)
		deadline, _ := ctx.Deadline()
		conn.SetReadDeadline(deadline)
		conn.SetWriteDeadline(deadline)
		return run(conn)
	}
}
