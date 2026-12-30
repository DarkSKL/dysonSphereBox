package gamebridge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestCallAction 验证动作使用同一连接动态编号、原会话及操作标识。
func TestCallAction(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		result, err := Call(ctx, "game.test", "execute", "save1", "operation1", map[string]any{"value": 1})
		if err == nil && result["operationId"] != "operation1" {
			err = fmt.Errorf("回执缺少操作编号：%v", result)
		}
		done <- err
	}()
	path := filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json")
	var endpoint struct{ Port int }
	for endpoint.Port == 0 {
		raw, _ := os.ReadFile(path)
		if json.Unmarshal(raw, &endpoint) == nil && endpoint.Port > 0 {
			break
		}
		select {
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, fmt.Sprintf("ws://127.0.0.1:%d/bridge", endpoint.Port), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetReadDeadline(deadline)
	send := func(value string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"msgType":"seq","opcode":1,"seq":1,"data":{"protocolVersion":1}}`)
	var hello map[string]any
	if err := conn.ReadJSON(&hello); err != nil || hello["code"] != float64(0) {
		t.Fatal(hello, err)
	}
	var req struct {
		Opcode, Seq int
		Data        map[string]any
	}
	if err := conn.ReadJSON(&req); err != nil || req.Opcode != 2 || req.Seq != 1 {
		t.Fatal(req, err)
	}
	send(`{"msgType":"ack","opcode":2,"ack":1,"code":0,"data":{"revision":1,"services":[{"name":"game.test","opcode":7345,"kind":"action","inputSchema":{},"outputSchema":{}}],"nextCursor":null}}`)
	req.Data = nil
	if err := conn.ReadJSON(&req); err != nil || req.Opcode != 7345 || req.Seq != 2 || req.Data["phase"] != "execute" || req.Data["sessionId"] != "save1" || req.Data["operationId"] != "operation1" {
		t.Fatal(req, err)
	}
	send(`{"msgType":"push","opcode":6,"data":{}}`)
	send(`{"msgType":"ack","opcode":7345,"ack":2,"code":0,"data":{"status":"pending"}}`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
