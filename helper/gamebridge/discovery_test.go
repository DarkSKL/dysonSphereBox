package gamebridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestDiscover 模拟插件反连，验证独占发布、版本切换、分页及清理。
func TestDiscover(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	path := filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		result, err := Discover(ctx)
		if err == nil && (result.Revision != 2 || len(result.Services) != 2 || result.Services[0]["name"] != "tool3") {
			err = fmt.Errorf("目录错误：%v", result)
		}
		done <- err
	}()
	var endpoint struct{ Port int }
	for endpoint.Port == 0 {
		raw, _ := os.ReadFile(path)
		if json.Unmarshal(raw, &endpoint) == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatal(err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, err := Discover(ctx); err == nil {
		t.Fatal("重复占用端点")
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, fmt.Sprintf("ws://127.0.0.1:%d/bridge", endpoint.Port), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetReadDeadline(deadline)
	send := func(s string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"msgType":"seq","opcode":1,"seq":1,"data":{"protocolVersion":1}}`)
	var hello map[string]any
	if err := conn.ReadJSON(&hello); err != nil || hello["code"] != float64(0) || hello["ack"] != float64(1) {
		t.Fatal(hello, err)
	}
	for seq := 1; seq <= 4; seq++ {
		var req struct {
			Opcode, Seq int
			Data        struct {
				Cursor   string
				Revision int
			}
		}
		if err := conn.ReadJSON(&req); err != nil || req.Opcode != 2 || req.Seq != seq {
			t.Fatal(req, err)
		}
		cursor := "null"
		if seq%2 == 1 {
			if req.Data.Cursor != "" || req.Data.Revision != 0 {
				t.Fatal(req)
			}
			cursor = `"next"`
		} else if req.Data.Cursor != "next" || req.Data.Revision != seq/2 {
			t.Fatal(req)
		}
		rev := 1
		if seq > 1 {
			rev = 2
		}
		send(fmt.Sprintf(`{"msgType":"ack","opcode":2,"ack":%d,"code":0,"data":{"revision":%d,"services":[{"name":"tool%d","opcode":%d,"kind":"query","inputSchema":{},"outputSchema":{}}],"nextCursor":%s}}`, seq, rev, seq, 2000+seq, cursor))
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("端点未清理", err)
	}
}

// TestCancel 验证游戏未连接时取消等待也能释放发现文件。
func TestCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "endpoint.json")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := listen(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

// TestDiscoverCleansStaleEndpoint 验证无人监听的残留端点会被清理并重新发布。
func TestDiscoverCleansStaleEndpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "endpoint.json")
	dead, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := dead.Addr().(*net.TCPAddr).Port
	dead.Close()
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"port":%d}`, deadPort)), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := listen(ctx, path)
		done <- err
	}()
	var endpoint struct{ Port int }
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		raw, readErr := os.ReadFile(path)
		if readErr == nil && json.Unmarshal(raw, &endpoint) == nil && endpoint.Port > 0 && endpoint.Port != deadPort {
			break
		}
		select {
		case err := <-done:
			t.Fatal(err)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	if endpoint.Port == 0 || endpoint.Port == deadPort {
		t.Fatal("残留端点未被替换", endpoint)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("端点未清理", err)
	}
}

// TestDiscoverRejectsLiveEndpoint 验证活动守护进程占用端点时返回明确提示且不删除文件。
func TestDiscoverRejectsLiveEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "endpoint.json")
	live, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	port := live.Addr().(*net.TCPAddr).Port
	content := []byte(fmt.Sprintf(`{"port":%d}`, port))
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	ctrl, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	ctrlPort := ctrl.Addr().(*net.TCPAddr).Port
	meta := []byte(fmt.Sprintf(`{"pid":4242,"ctrlPort":%d,"bridgePort":%d}`, ctrlPort, port))
	if err := os.WriteFile(filepath.Join(dir, "cli_daemon.json"), meta, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err = listen(ctx, path)
	if err == nil || !strings.Contains(err.Error(), "bridge_cli") || !strings.Contains(err.Error(), "4242") {
		t.Fatal("未提示活动守护进程", err)
	}
	raw, readErr := os.ReadFile(path)
	if readErr != nil || string(raw) != string(content) {
		t.Fatal("活动端点被改写", string(raw), readErr)
	}
}

// TestDiscoverRejectsInvalidEndpoint 验证无法识别的端点内容不会被自动删除。
func TestDiscoverRejectsInvalidEndpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "endpoint.json")
	content := []byte("not-json")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err := listen(ctx, path)
	if err == nil || !strings.Contains(err.Error(), "无法识别") {
		t.Fatal(err)
	}
	raw, readErr := os.ReadFile(path)
	if readErr != nil || string(raw) != string(content) {
		t.Fatal("无效端点被改写", string(raw), readErr)
	}
}
