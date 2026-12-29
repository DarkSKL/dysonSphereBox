package build

// 文件职责：核对端口工作区的清空与隔离；使用：比较多次顺序查询和独立索引；边界：不以相同出口代替完整点列与代价比较。

import (
	"reflect"
	"testing"
)

// TestDensePortalScratchIsolation 职责：确保本次前缀不会覆盖已返回路线；使用：高低层、不同方向和占用变更；边界：空路由环境不模拟建筑碰撞。
func TestDensePortalScratchIsolation(t *testing.T) {
	first, last := &placed{a: vector{1.5, 2.25, 0}}, &placed{a: vector{7.75, 6.25, 0}}
	fresh := func() *transportEnvironment {
		return &transportEnvironment{maximum: vector{10, 10, 8}, densePorts: &denseRoutePortIndex{}, blocked: make(map[vector]bool)}
	}
	portals := func(e *transportEnvironment) []denseRoutePortal {
		return e.densePortals(first, first, last, vector{x: 1}, true, false, 5)
	}
	env := fresh()
	expected, retained := portals(fresh()), portals(env)
	if len(expected) < 2 || !reflect.DeepEqual(expected, retained) {
		t.Fatal("未取得可比较的多层端口")
	}
	for i := 0; i < 6; i++ {
		env.densePortals(last, first, last, vector{y: -1}, false, false, float64(i))
		if !reflect.DeepEqual(expected, retained) {
			t.Fatal("复用缓冲改动了既有结果")
		}
	}
	retained[0].points[0].x = 9999
	if !reflect.DeepEqual(expected, portals(env)) {
		t.Fatal("端口返回值泄露到工作区")
	}
	// 在先前选中的出口增设真实带节点；复用结果应与新建索引一致。
	end := expected[0].points[len(expected[0].points)-1]
	extra := &placed{a: end}
	occupied := map[[3]int][]*placed{denseRouteNodeCell(denseRouteWorld(end)): {extra}}
	other := fresh()
	env.densePorts.nodes = occupied
	other.densePorts.nodes = occupied
	a, b := portals(env), portals(other)
	if !reflect.DeepEqual(a, b) || reflect.DeepEqual(a, expected) {
		t.Fatal("上一次净距或落点判定没有失效")
	}
}
