package build

// 文件职责：验证实物近接、原折角穿线和接角加坡的适用边界。
// 使用：在同一条格边上核对来源、替代和退出。边界：独立于输入物品、实体编号和机排方向。

import (
	"testing"
)

// TestConveyorGradePortalCorner 职责：新增接角必须解除已知平面穿带，不能引入新的高位接触。
// 使用：从有分数坐标的实物端口接到半层整数格。边界：端点保持不动，坡长不足仍拒绝。
func TestConveyorGradePortalCorner(t *testing.T) {
	a, v, p := vector{.5, 0, 0}, vector{1, 0, 0}, vector{1, 1, .5}
	c := &conveyorOccupancy{bins: make(map[[3]int]*conveyorJunction)}
	index := &denseRoutePortIndex{crossings: c}
	if _, ok := index.gradePortalCorner(a, v, p); ok {
		t.Fatal("无穿带不应增加候选")
	}
	c.register(conveyorLine(vector{0, .5, 0}, vector{2, .5, 0}))
	if q, ok := index.gradePortalCorner(a, v, p); !ok || q != (vector{1, 0, .25}) {
		t.Fatalf("转角应连续分坡 %v", q)
	}
	if _, ok := index.gradePortalCorner(a, v, vector{1, .75, 1}); ok {
		t.Fatal("水平长度不足")
	}
	c.register(conveyorLine(vector{0, .5, .375}, vector{2, .5, .375}))
	if _, ok := index.gradePortalCorner(a, v, p); ok {
		t.Fatal("消除平面穿带的同时引入高架穿带")
	}
}

// TestConveyorGradeNearThrough 职责：两条滑移后仍几乎交换高度的坡道应获得软穿越代价。
// 使用：在相邻平面桶核验错位坡和共享接头。边界：未启用时与原精确相交计算一致。
func TestConveyorGradeNearThrough(t *testing.T) {
	a, p := vector{0, 0, 0}, vector{1, 0, .5}
	for _, active := range []bool{false, true} {
		c := &conveyorOccupancy{geometry: &denseRoutePortIndex{}, bins: make(map[[3]int]*conveyorJunction), gradeClearance: active}
		c.register(conveyorLine(vector{0, -.001, .5}, vector{1, -.001, 0}))
		if (c.segment(a, p) >= conveyorCrossCost) != active {
			t.Fatalf("异段近交代价与启用状态不符 %v", active)
		}
		if c.nearGradeThrough(conveyorLine(a, p), conveyorLine(p, vector{2, 0, 1})) {
			t.Fatal("正常接头不应触发")
		}
		if c.segment(vector{0, .3, 0}, vector{1, .3, .5}) >= conveyorCrossCost {
			t.Fatal("远处平行带误触发")
		}
	}
}
