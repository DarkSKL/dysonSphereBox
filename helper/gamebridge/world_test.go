package gamebridge

// 文件职责：验证游戏会话握手、同连接观测批次及读档变更检测。
// 使用：模拟本地插件 WebSocket；边界：不连接真实游戏或执行动作。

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

// TestObserveWorld 职责：验证动态能力查询、进档标识及跨批次拒绝；使用：世界读取协议回归；边界：模拟插件回包。
func TestObserveWorld(t *testing.T) {
	for _, changed := range []bool{false, true} {
		name := "same-session"
		if changed {
			name = "reload"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("LOCALAPPDATA", root)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			type outcome struct {
				world WorldObservation
				err   error
			}
			done := make(chan outcome, 1)
			go func() { world, err := ObserveWorld(ctx); done <- outcome{world, err} }()
			path := filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json")
			var endpoint struct{ Port int }
			for endpoint.Port == 0 {
				raw, _ := os.ReadFile(path)
				_ = json.Unmarshal(raw, &endpoint)
				if endpoint.Port > 0 {
					break
				}
				select {
				case result := <-done:
					t.Fatal(result.err)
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
			_ = conn.SetReadDeadline(deadline)
			send := func(repl any) {
				t.Helper()
				if err := conn.WriteJSON(repl); err != nil {
					t.Fatal(err)
				}
			}
			send(map[string]any{"msgType": "seq", "opcode": 1, "seq": 1, "data": map[string]any{"protocolVersion": 1}})
			var hello map[string]any
			if err := conn.ReadJSON(&hello); err != nil {
				t.Fatal(err)
			}
			for i, opcode := range []int{2, 3, 3210, 3211, 3} {
				var req struct {
					Opcode, Seq int
					Data        map[string]any
				}
				if err := conn.ReadJSON(&req); err != nil || req.Opcode != opcode || req.Seq != i+1 {
					t.Fatalf("request: %+v %v", req, err)
				}
				var data map[string]any
				switch opcode {
				case 2:
					data = map[string]any{"revision": 1, "services": []any{map[string]any{"name": "game.world.overview", "opcode": 3210, "kind": "query", "inputSchema": map[string]any{}, "outputSchema": map[string]any{}}, map[string]any{"name": "game.inventory.summary", "opcode": 3211, "kind": "query", "inputSchema": map[string]any{}, "outputSchema": map[string]any{}}}, "nextCursor": nil}
				case 3:
					id := "world-1"
					if changed && i == 4 {
						id = "world-2"
					}
					data = map[string]any{"sessionId": id, "saveRef": nil, "phase": "running", "mode": "single", "planetId": 101, "tick": fmt.Sprint(100 + i)}
				case 3210, 3211:
					if req.Data["sessionId"] != "world-1" {
						t.Fatal("query lacks session")
					}
					data = map[string]any{"tick": fmt.Sprint(100 + i), "planetId": 101, "mode": "single", "count": 5, "items": []any{}}
				}
				send(map[string]any{"msgType": "ack", "opcode": opcode, "ack": req.Seq, "code": 0, "data": data})
			}
			result := <-done
			if changed {
				if result.err == nil {
					t.Fatal("跨进档观测被接受")
				}
				return
			}
			if result.err != nil || result.world.SessionID != "world-1" || result.world.Tick != "104" || result.world.Inventory["count"] != float64(5) {
				t.Fatalf("invalid observation %+v %v", result.world, result.err)
			}
		})
	}
}
