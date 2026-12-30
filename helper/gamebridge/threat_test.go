package gamebridge

import (
	"strconv"
	"testing"
)

// TestThreatTracker 职责：核对满值、波次、重复事件及连续解除条件；使用：敌情仲裁回归测试；边界：比例四舍五入不能替代真实威胁值。
func TestThreatTracker(t *testing.T) {
	var tracker ThreatTracker
	observe := func(tick int, threat, waves float64, assault, partial bool, want bool, wantError bool) {
		t.Helper()
		data := map[string]any{"tick": strconv.Itoa(tick), "reason": "OK", "combatMode": true, "planetId": 101, "starId": 1, "groundIncomplete": partial, "groundBases": []any{map[string]any{"baseId": float64(1), "threat": threat, "maxThreat": float64(100000), "threatRatio": float64(1), "waves": waves, "hasAssault": assault}}, "spaceHives": []any{}}
		active, err := tracker.Observe("save-1", data)
		if active != want || (err != nil) != wantError {
			t.Fatalf("tick %d: active=%v err=%v", tick, active, err)
		}
	}
	observe(1, 99999, 10, false, false, false, false)
	observe(2, 100000, 10, false, false, true, false)
	observe(3, 0, 10, false, false, true, false)
	observe(3, 0, 10, false, false, true, false)
	observe(4, 0, 10, false, true, true, true)
	observe(5, 0, 10, false, false, true, false)
	observe(6, 0, 10, false, false, false, false)
	observe(7, 0, 11, false, false, true, false)
	observe(8, 0, 11, true, false, true, false)
	observe(7, 0, 11, false, false, true, true)
}
