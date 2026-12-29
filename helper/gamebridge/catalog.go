package gamebridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/gorilla/websocket"
)

// Catalog 职责：保存单一版本的工具快照。使用：Wails 返回给调用方。
// 边界：保留插件和第三方 Mod 的全部描述字段，编号仅在原连接有效。
type Catalog struct {
	Revision int64            `json:"revision"`
	Services []map[string]any `json:"services"`
}

// cursorID 限制插件分页标识的字符和长度，避免回传任意数据。
var cursorID = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,96}$`)

// readPacket 仅解析协议规定的文本帧，拒绝二进制消息。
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

// readCatalog 完成版本协商，按序读取目录；目录变更时丢弃旧页并有限重试。
func readCatalog(conn *websocket.Conn) (Catalog, error) {
	return readCatalogSequence(conn, new(int))
}

func readCatalogSequence(conn *websocket.Conn, seq *int) (Catalog, error) {
	var hello struct {
		MsgType     string
		Opcode, Seq int
		Ack, Code   json.RawMessage
		Data        struct{ ProtocolVersion int }
	}
	if err := readPacket(conn, &hello); err != nil {
		return Catalog{}, err
	}
	if hello.MsgType != "seq" || hello.Opcode != 1 || hello.Seq != 1 || hello.Ack != nil || hello.Code != nil {
		return Catalog{}, errors.New("游戏桥 Hello 请求无效")
	}
	code, data := 0, map[string]any{}
	if hello.Data.ProtocolVersion != 1 {
		code = 1
		data["protocolVersion"] = 1
	}
	if err := conn.WriteJSON(map[string]any{"msgType": "ack", "opcode": 1, "ack": 1, "code": code, "data": data}); err != nil {
		return Catalog{}, err
	}
	if code != 0 {
		return Catalog{}, errors.New("游戏桥协议版本不匹配，需要版本 1")
	}
	*seq = 0
retry:
	for attempt := 0; attempt < 3; attempt++ {
		result := Catalog{Services: []map[string]any{}}
		names, opcodes, cursors := map[string]bool{}, map[int32]bool{}, map[string]bool{}
		data = map[string]any{}
		for page := 0; page < 128; page++ {
			*seq++
			if err := conn.WriteJSON(map[string]any{"msgType": "seq", "opcode": 2, "seq": *seq, "data": data}); err != nil {
				return Catalog{}, err
			}
			var reply struct {
				MsgType     string
				Opcode, Ack int
				Code        *int
				Data        json.RawMessage
			}
			changed := false
			for {
				if err := readPacket(conn, &reply); err != nil {
					return Catalog{}, err
				}
				if reply.MsgType != "push" {
					break
				}
				changed = changed || reply.Opcode == 6
				reply.MsgType = ""
				reply.Opcode = 0
				reply.Ack = 0
				reply.Code = nil
				reply.Data = nil
			}
			if reply.MsgType != "ack" || reply.Opcode != 2 || reply.Ack != *seq || reply.Code == nil {
				return Catalog{}, errors.New("工具目录响应与请求不匹配")
			}
			if changed || *reply.Code == 6 {
				continue retry
			}
			if *reply.Code != 0 {
				return Catalog{}, fmt.Errorf("游戏拒绝读取工具目录，错误码 %d", *reply.Code)
			}
			var p struct {
				Revision   int64
				Services   []map[string]any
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
			for _, item := range p.Services {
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
			result.Services = append(result.Services, p.Services...)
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
