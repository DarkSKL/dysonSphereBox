package gamebridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// mutationLock 职责：串行化盒子内所有游戏写入；使用：两种助手；边界：插件外部的玩家操作仍由预检核对。
var mutationLock sync.Mutex

// AcquireMutation 职责：获取独占游戏写入资源（机甲、库存及设施）；使用：动作提交和查回；边界：忙时拒绝，不排队旧指令。
func AcquireMutation() (func(), error) {
	if !mutationLock.TryLock() {
		return nil, errors.New("游戏控制权正在被其他动作使用")
	}
	return mutationLock.Unlock, nil
}

// ValidActionIdentity 职责：检查插件接受的会话与操作编号范围；使用：持久化意图前；边界：仅检查格式，不证明进档当前有效。
func ValidActionIdentity(session, operation string) bool {
	return cursorID.MatchString(session) && cursorID.MatchString(operation)
}

// SubmitObserved 职责：同连接核对进档、预检、敌情与控制权后提交唯一动作；使用：玩家确认的专业角色动作；边界：submit 必须先持久化再调用发送函数。
func SubmitObserved(ctx context.Context, name, session, operation string, args map[string]any, expected WorldObservation, checkThreat func(map[string]any) error, submit func(func() error) error) (map[string]any, error) {
	if !ValidActionIdentity(session, operation) || expected.SessionID != session {
		return nil, errors.New("动作进档或编号无效")
	}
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
		var action, threat int
		for _, tool := range catalog.Services {
			if tool["name"] == name && tool["kind"] == "action" {
				action = int(tool["opcode"].(float64))
			}
			if tool["name"] == "game.darkfog.status" && tool["kind"] == "query" {
				threat = int(tool["opcode"].(float64))
			}
		}
		if action == 0 || threat == 0 {
			return nil, errors.New("当前插件缺少动作或敌情核对能力")
		}
		checkState := func() error {
			state, err := request(conn, &seq, 3, map[string]any{})
			if err != nil {
				return err
			}
			current, err := decodeWorldSession(state)
			if err != nil {
				return err
			}
			if current.SessionID != session || current.Phase != "running" {
				return errors.New("动作前进档已变化或游戏未运行")
			}
			if expected.Tick == "" {
				expected = current
				return nil
			}
			before, _ := strconv.ParseInt(expected.Tick, 10, 64)
			after, _ := strconv.ParseInt(current.Tick, 10, 64)
			if current.Mode != expected.Mode || !samePlanet(current.PlanetID, expected.PlanetID) || after < before {
				return errors.New("动作前进档、位置或游戏时钟已变化")
			}
			return nil
		}
		if err := checkState(); err != nil {
			return nil, err
		}
		preview, err := request(conn, &seq, action, map[string]any{"sessionId": session, "phase": "preview", "args": args})
		if err != nil {
			return nil, err
		}
		if preview["executable"] != true {
			return nil, errors.New("动作重新预检未通过")
		}
		observed, err := request(conn, &seq, threat, map[string]any{"sessionId": session, "args": map[string]any{}})
		if err != nil {
			return nil, err
		}
		if err := checkThreat(observed); err != nil {
			return nil, err
		}
		if err := checkState(); err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		seq++
		if err := submit(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			// 仅在控制权锁内写出数据包，等待回执在锁外完成，玩家停止不被插件响应阻塞。
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			return conn.WriteJSON(map[string]any{"msgType": "seq", "opcode": action, "seq": seq, "data": map[string]any{"sessionId": session, "phase": "execute", "operationId": operation, "args": args}})
		}); err != nil {
			return nil, err
		}
		return readResponse(conn, seq, action)
	})
}
