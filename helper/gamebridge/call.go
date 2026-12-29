package gamebridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gorilla/websocket"
)

// Call 在当前连接目录中解析工具名称后调用，动态 opcode 只在此连接使用。
func Call(ctx context.Context, name, phase, sessionID, operationID string, args map[string]any) (map[string]any, error) {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		return nil, errors.New("无法定位游戏桥目录")
	}
	return withConnection(ctx, filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json"), func(conn *websocket.Conn) (map[string]any, error) {
		seq := 0
		catalog, err := readCatalogSequence(conn, &seq)
		if err != nil {
			return nil, err
		}
		if phase == "result" {
			if !cursorID.MatchString(sessionID) || !cursorID.MatchString(operationID) {
				return nil, errors.New("会话或操作编号无效")
			}
			return request(conn, &seq, 5, map[string]any{"sessionId": sessionID, "operationId": operationID})
		}
		for _, tool := range catalog.Services {
			if tool["name"] != name {
				continue
			}
			kind := "query"
			if phase != "query" {
				kind = "action"
			}
			if tool["kind"] != kind {
				return nil, fmt.Errorf("工具类型不支持 %s", phase)
			}
			if args == nil {
				args = map[string]any{}
			}
			data := map[string]any{"args": args}
			if phase == "execute" {
				if !cursorID.MatchString(sessionID) || !cursorID.MatchString(operationID) {
					return nil, errors.New("执行须提供预览对应的会话编号与唯一操作编号")
				}
				data["operationId"] = operationID
			}
			if sessionID == "" && tool["requiresSession"] != false {
				state, err := request(conn, &seq, 3, map[string]any{})
				if err != nil {
					return nil, err
				}
				sessionID, _ = state["sessionId"].(string)
				if sessionID == "" {
					return nil, errors.New("游戏会话未就绪")
				}
			}
			if sessionID != "" {
				if !cursorID.MatchString(sessionID) {
					return nil, errors.New("会话编号无效")
				}
				data["sessionId"] = sessionID
			}
			if kind == "action" {
				data["phase"] = phase
			}
			result, err := request(conn, &seq, int(tool["opcode"].(float64)), data)
			if err != nil {
				return nil, err
			}
			return map[string]any{"sessionId": sessionID, "operationId": operationID, "data": result}, nil
		}
		return nil, fmt.Errorf("游戏工具不存在：%s", name)
	})
}

// request 读取与请求匹配的应答，跳过插件异步推送。
func request(conn *websocket.Conn, seq *int, opcode int, data map[string]any) (map[string]any, error) {
	*seq++
	if err := conn.WriteJSON(map[string]any{"msgType": "seq", "opcode": opcode, "seq": *seq, "data": data}); err != nil {
		return nil, err
	}
	for {
		var reply struct {
			MsgType     string
			Opcode, Ack int
			Code        *int
			Data        map[string]any
		}
		if err := readPacket(conn, &reply); err != nil {
			return nil, err
		}
		if reply.MsgType == "push" {
			continue
		}
		if reply.MsgType != "ack" || reply.Opcode != opcode || reply.Ack != *seq || reply.Code == nil {
			return nil, errors.New("游戏工具应答不匹配")
		}
		if *reply.Code != 0 {
			return nil, fmt.Errorf("游戏拒绝操作，错误码 %d：%v", *reply.Code, reply.Data)
		}
		return reply.Data, nil
	}
}
