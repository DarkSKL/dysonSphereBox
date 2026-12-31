package gamebridge

// 文件职责：验证协议握手，分页读取当前连接的完整目录。
// 使用：初始连接与目录热更新共用。边界：不把动态编号缓存到另一条连接。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/gorilla/websocket"
)

// Catalog 职责：保存单一版本的工具快照。使用：Wails 返回给调用方。
// 边界：保留插件和第三方 Mod 的全部描述字段，编号仅在原连接有效。
type Catalog struct {
	// generation 记录本连接已消费的变更推送次数，防止分页重试后重复刷新，不向前端输出。
	generation uint64
	// Revision 职责：标记一组分页的共同修订号，不跨连接复用。
	Revision int64 `json:"revision"`
	// Services 职责：保留全部原始描述字段，编号只属于当前连接。
	Services []map[string]any `json:"services"`
}

// cursorID 职责：约束协议标识字符与长度；使用：游标、订阅、进档和操作编号；边界：不判断所有权。
var cursorID = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,96}$`)

// readPacket 职责：解析协议文本帧；使用：Hello 与唯一读协程；边界：拒绝二进制消息。
func readPacket(conn *websocket.Conn, dst any) error {
	kind, body, err := conn.ReadMessage()
	if err != nil {
		return fmt.Errorf("读取游戏桥消息失败：%w", err)
	}
	if kind != websocket.TextMessage {
		return errors.New("游戏桥只接受文本消息")
	}
	return json.Unmarshal(body, dst)
}

// hello 职责：确认由 Mod 发起的版本协商；使用：在唯一读循环启动前；边界：只接受协议一的首包。
func (w *wire) hello() error {
	conn := w.conn
	var hello struct {
		MsgType     string
		Opcode, Seq int
		Ack, Code   json.RawMessage
		Data        struct {
			ProtocolVersion int
			Features        []string
		}
	}
	if err := readPacket(conn, &hello); err != nil {
		return err
	}
	if hello.MsgType != "seq" || hello.Opcode != 1 || hello.Seq != 1 || hello.Ack != nil || hello.Code != nil {
		return errors.New("游戏桥 Hello 请求无效")
	}
	code, data := 0, map[string]any{}
	if hello.Data.ProtocolVersion != 1 {
		code = 1
		data["protocolVersion"] = 1
	} else {
		var shared []string
		for _, feature := range []string{"catalog_metadata_v1", "runtime_telemetry_v1", "capability_skills_v1"} {
			if slices.Contains(hello.Data.Features, feature) {
				shared = append(shared, feature)
				if feature == "runtime_telemetry_v1" {
					w.telemetry = true
				} else if feature == "capability_skills_v1" {
					w.skills = true
				}
			}
		}
		if len(shared) > 0 {
			data["features"] = shared
		}
	}
	if err := conn.WriteJSON(map[string]any{"msgType": "ack", "opcode": 1, "ack": 1, "code": code, "data": data}); err != nil {
		return err
	}
	if code != 0 {
		return errors.New("游戏桥协议版本不匹配，需要版本 1")
	}

	return nil
}

// fetchCatalog 职责：校验并汇总同一修订版的所有页；使用：首次握手和目录热刷新；边界：变更通知、分页过期或版本变化均从首页重试。
func fetchCatalog(ctx context.Context, w *wire) (Catalog, error) {
retry:
	for attempt := 0; attempt < 3; attempt++ {
		generation := w.changes.Load()
		result := Catalog{generation: generation, Services: []map[string]any{}}
		names, opcodes, cursors := map[string]bool{}, map[int32]bool{}, map[string]bool{}
		data := map[string]any{}
		for page := 0; page < 128; page++ {
			reply, err := w.exchange(ctx, 2, data, nil)
			if err != nil {
				return Catalog{}, err
			}
			if w.changes.Load() != generation || *reply.Code == 6 {
				continue retry
			}
			if *reply.Code != 0 {
				return Catalog{}, fmt.Errorf("游戏拒绝读取工具目录，错误码 %d", *reply.Code)
			}
			var p struct {
				Revision   int64
				Services   []json.RawMessage
				NextCursor json.RawMessage
			}
			if err := json.Unmarshal(reply.Data, &p); err != nil {
				return Catalog{}, err
			}
			if p.Revision <= 0 || p.Services == nil || len(p.Services) > 32 {
				return Catalog{}, errors.New("工具目录页无效")
			}
			if page > 0 && p.Revision != result.Revision {
				continue retry
			}
			result.Revision = p.Revision
			items := make([]map[string]any, 0, len(p.Services))
			for _, raw := range p.Services {
				item, err := decodeService(raw, w.skills)
				if err != nil {
					return Catalog{}, err
				}
				items = append(items, item)
				name, _ := item["name"].(string)
				number, _ := item["opcode"].(float64)
				op := int32(number)
				kind, _ := item["kind"].(string)
				_, input := item["inputSchema"].(map[string]any)
				_, output := item["outputSchema"].(map[string]any)
				if name == "" || names[name] || op < 2000 || float64(op) != number || opcodes[op] || !input || !output || (kind != "query" && kind != "action" && kind != "stream") {
					return Catalog{}, fmt.Errorf("游戏工具描述无效或重复：%q", name)
				}
				names[name], opcodes[op] = true, true
			}
			result.Services = append(result.Services, items...)
			if string(p.NextCursor) == "null" {
				return result, nil
			}
			var cursor string
			if json.Unmarshal(p.NextCursor, &cursor) != nil || !cursorID.MatchString(cursor) || cursors[cursor] || len(p.Services) == 0 {
				return Catalog{}, errors.New("游戏工具分页游标无效")
			}
			cursors[cursor] = true
			data = map[string]any{"revision": p.Revision, "cursor": cursor}
		}
		return Catalog{}, errors.New("游戏工具目录超过 128 页")
	}
	return Catalog{}, errors.New("游戏工具目录连续变化，请重试")
}
