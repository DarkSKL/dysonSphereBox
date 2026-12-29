package gamebridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gorilla/websocket"
)

// Discover 职责：按插件约定发布本机端点并等候反向连接。
// 使用：服务传入带期限的上下文。边界：不覆盖其他桥接程序的文件。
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
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return zero, fmt.Errorf("游戏桥端点已存在，请先退出其他桥接脚本或等待当前查询结束：%s", path)
	}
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
