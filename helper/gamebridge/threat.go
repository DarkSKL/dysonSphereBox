package gamebridge

import (
	"errors"
	"fmt"
	"strconv"
)

// ThreatTracker 职责：按进档与敌情来源检测满值、进攻和波次变化；使用：动作仲裁；边界：缺少完整观测时保持冻结，连续两次清晰观测才解除。
type ThreatTracker struct {
	session string
	tick    int64
	waves   map[string]float64
	active  bool
	clear   int
}

// Observe 职责：消费可靠的黑雾状态；使用：普通动作预检和防御复核；边界：威胁比例仅用于展示，缺字段或乱序不能解除冻结。
func (t *ThreatTracker) Observe(session string, data map[string]any) (active bool, problem error) {
	defer func() {
		if problem != nil {
			t.clear = 0
		}
	}()
	if t.session != session {
		*t = ThreatTracker{session: session, waves: map[string]float64{}}
	}
	value, ok := data["tick"].(string)
	tick, err := strconv.ParseInt(value, 10, 64)
	if !ok || err != nil || tick < t.tick {
		return t.active, errors.New("敌情观测时钟异常")
	}
	combat, ok := data["combatMode"].(bool)
	if !ok {
		return t.active, errors.New("敌情观测缺少战斗模式")
	}
	if !combat {
		t.active, t.clear, t.tick = false, 0, tick
		return false, nil
	}
	if data["reason"] != "OK" || data["groundIncomplete"] == true || data["spaceIncomplete"] == true {
		t.clear = 0
		return t.active, errors.New("敌情数据不完整，普通动作暂停")
	}
	threat := false
	waves := map[string]float64{}
	for key, id := range map[string]string{"groundBases": "baseId", "spaceHives": "hiveAstroId"} {
		rows, ok := data[key].([]any)
		if !ok {
			return t.active, errors.New("敌情来源列表缺失")
		}
		for _, row := range rows {
			item, ok := row.(map[string]any)
			if !ok {
				return t.active, errors.New("敌情来源无效")
			}
			identifier, a := item[id].(float64)
			amount, b := item["threat"].(float64)
			max, c := item["maxThreat"].(float64)
			wave, d := item["waves"].(float64)
			if !a || !b || !c || !d {
				return t.active, errors.New("敌情来源字段不完整")
			}
			source := fmt.Sprintf("%s:%v:%v:%v", key, data["planetId"], data["starId"], identifier)
			if key == "spaceHives" {
				source = fmt.Sprintf("%s:%v:%v", key, item["starId"], identifier)
			}
			previous, known := t.waves[source]
			assault, _ := item["assaultingCount"].(float64)
			threat = threat || (max > 0 && amount >= max) || item["hasAssault"] == true || assault > 0 || (known && wave > previous)
			waves[source] = wave
		}
	}
	t.waves = waves
	if threat {
		t.active, t.clear = true, 0
	} else if t.active && tick > t.tick {
		t.clear++
		if t.clear >= 2 {
			t.active = false
			t.clear = 0
		}
	}
	t.tick = tick
	return t.active, nil
}
