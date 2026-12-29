package gamebridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
