package gamebridge

// 文件职责：在同一个游戏桥连接中读取世界会话、概况和背包快照。
// 使用：游戏助手主动观测；边界：只读查询，切档、位置变化或时钟回退时拒绝混合不同观测批次。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
)

// WorldObservation 职责：保存一次经会话核对的游戏事实；使用：游戏助手世界状态；边界：仅代表采样时刻，不代表持续连接。
type WorldObservation struct {
	// SessionID 职责：当前进档标识；使用：绑定和变更核对；边界：不能跨读档复用。
	SessionID string `json:"sessionId"`
	// SaveRef 职责：插件报告的存档引用；使用：显示及核对；边界：空值不能证明同一存档。
	SaveRef string `json:"saveRef"`
	// Phase 职责：游戏运行阶段；使用：判断是否进档；边界：菜单与加载阶段不读取现场。
	Phase string `json:"phase"`
	// Mode 职责：游戏模式；使用：状态显示和前后核对；边界：不代表写入授权。
	Mode string `json:"mode"`
	// Tick 职责：游戏时钟；使用：批次核验；边界：协议字符串避免整数精度丢失。
	Tick string `json:"tick"`
	// PlanetID 职责：当前星球标识；使用：区分地表与太空；边界：太空下可为空。
	PlanetID *int `json:"planetId"`
	// ObservedAt 职责：采样完成时间；使用：有效期判断；边界：本机毫秒时间。
	ObservedAt int64 `json:"observedAt"`
	// Overview 职责：概况读数；使用：规划事实；边界：仅对应观测时刻。
	Overview map[string]any `json:"overview,omitempty"`
	// Inventory 职责：玩家背包读数；使用：物料事实；边界：不包含手持及物流栏。
	Inventory map[string]any `json:"inventory,omitempty"`
	// Capabilities 职责：保存当前进档目录的能力名称与参数 Schema；使用：专业角色注册；边界：连接批次内发现，不落库或沿用旧 opcode。
	Capabilities []Capability `json:"-"`
	// Threat 职责：保存本次同进档敌情；使用：控制权复核；边界：没有能力时为空，不表示无敌情。
	Threat map[string]any `json:"-"`
}

// ObserveWorld 职责：读取同一进档中的连续只读概况与背包；使用：显式刷新或模型读数；边界：不执行动作、不创建存档，不将不存在的 saveRef 视为相同世界。
func ObserveWorld(ctx context.Context) (WorldObservation, error) {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		return WorldObservation{}, errors.New("无法定位游戏桥目录")
	}
	return withConnection(ctx, filepath.Join(root, "DysonSphereBox", "bridge", "endpoint.json"), readWorldObservation)
}

// readWorldObservation 职责：协商目录并检查查询前后的会话；使用：ObserveWorld；边界：协议失败或跨批次样本返回错误。
func readWorldObservation(conn *websocket.Conn) (WorldObservation, error) {
	seq := 0
	catalog, err := readCatalogSequence(conn, &seq)
	if err != nil {
		return WorldObservation{}, err
	}
	state, err := request(conn, &seq, 3, map[string]any{})
	if err != nil {
		return WorldObservation{}, err
	}
	first, err := decodeWorldSession(state)
	if err != nil {
		return WorldObservation{}, err
	}
	first.ObservedAt = time.Now().UnixMilli()
	if first.SessionID == "" {
		return first, nil
	}
	// 动态目录仅在当前连接内有效，查询均携带同一进档标识。
	queries := []struct {
		name string
		dest *map[string]any
	}{{"game.world.overview", &first.Overview}, {"game.inventory.summary", &first.Inventory}}
	for _, query := range queries {
		opcode := 0
		for _, tool := range catalog.Services {
			if tool["name"] == query.name && tool["kind"] == "query" {
				opcode = int(tool["opcode"].(float64))
				break
			}
		}
		if opcode == 0 {
			return WorldObservation{}, fmt.Errorf("游戏桥缺少只读能力 %s", query.name)
		}
		result, err := request(conn, &seq, opcode, map[string]any{"sessionId": first.SessionID, "args": map[string]any{}})
		if err != nil {
			return WorldObservation{}, err
		}
		*query.dest = result
	}
	for _, tool := range catalog.Services {
		if tool["name"] == "game.darkfog.status" && tool["kind"] == "query" {
			first.Threat, err = request(conn, &seq, int(tool["opcode"].(float64)), map[string]any{"sessionId": first.SessionID, "args": map[string]any{}})
			if err != nil {
				return WorldObservation{}, err
			}
			break
		}
	}
	state, err = request(conn, &seq, 3, map[string]any{})
	if err != nil {
		return WorldObservation{}, err
	}
	last, err := decodeWorldSession(state)
	if err != nil {
		return WorldObservation{}, err
	}
	startTick, _ := strconv.ParseInt(first.Tick, 10, 64)
	endTick, _ := strconv.ParseInt(last.Tick, 10, 64)
	overviewTick, err := observationTick(first.Overview)
	if err != nil {
		return WorldObservation{}, err
	}
	inventoryTick, err := observationTick(first.Inventory)
	if err != nil {
		return WorldObservation{}, err
	}
	var overviewPosition struct {
		PlanetID *int   `json:"planetId"`
		Mode     string `json:"mode"`
	}
	overviewJSON, err := json.Marshal(first.Overview)
	if err != nil {
		return WorldObservation{}, err
	}
	if err = json.Unmarshal(overviewJSON, &overviewPosition); err != nil || overviewPosition.Mode != first.Mode || !samePlanet(overviewPosition.PlanetID, first.PlanetID) {
		return WorldObservation{}, errors.New("世界概况与当前会话位置不一致")
	}
	if _, ok := first.Inventory["items"].([]any); !ok {
		return WorldObservation{}, errors.New("游戏背包返回无效")
	}
	if first.SessionID != last.SessionID || first.Mode != last.Mode || !samePlanet(first.PlanetID, last.PlanetID) || endTick < startTick || overviewTick < startTick || inventoryTick < overviewTick || endTick < inventoryTick {
		return WorldObservation{}, errors.New("游戏会话或时钟在观测期间发生变化，请重新读取")
	}
	last.Overview, last.Inventory = first.Overview, first.Inventory
	last.Threat = first.Threat
	last.Capabilities = catalogCapabilities(catalog)
	last.ObservedAt = time.Now().UnixMilli()
	return last, nil
}

// decodeWorldSession 职责：校验插件 opcode 3 会话状态；使用：观测前后；边界：只允许真实运行或暂停会话携带进档标识。
func decodeWorldSession(data map[string]any) (WorldObservation, error) {
	var result WorldObservation
	raw, err := json.Marshal(data)
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return result, err
	}
	if result.Phase == "" {
		return result, errors.New("游戏桥未返回会话阶段")
	}
	if result.SessionID == "" {
		return result, nil
	}
	if !cursorID.MatchString(result.SessionID) || (result.Phase != "running" && result.Phase != "paused") {
		return WorldObservation{}, errors.New("游戏进档标识无效")
	}
	if _, err = observationTick(data); err != nil {
		return WorldObservation{}, err
	}
	return result, nil
}

// observationTick 职责：验证协议字符串时钟；使用：检查跨查询时间；边界：拒绝缺失、格式错误或负数。
func observationTick(data map[string]any) (int64, error) {
	raw, ok := data["tick"].(string)
	if !ok {
		return 0, errors.New("游戏桥未返回有效时钟")
	}
	tick, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || tick < 0 {
		return 0, errors.New("游戏桥时钟无效")
	}
	return tick, nil
}

// samePlanet 职责：比较可空星球标识；使用：观测一致性校验；边界：太空位置可为空。
func samePlanet(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
