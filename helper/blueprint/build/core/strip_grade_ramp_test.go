package build

// 文件职责：验证限坡工艺板在两个分数坐标端口间真正构成可校验的通道。
// 使用：只在测试中创建一对已定向的开放带头。边界：不代替整厂原串、碰撞和吞吐复核。

import (
	"context"
	"testing"
)

// TestStripGradeRamps 职责：确认双端接入具备真实坡程。使用：验证默认状态、取消和成功试排。边界：试排不得直接提交任何带或反向修改原端口。
func TestStripGradeRamps(t *testing.T) {
	b, err := newBuilder(Setting{BeltLv: 3})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	first := b.make(2003, -1.25, .4, 0)
	from := b.make(2003, -.25, .4, 0)
	to := b.make(2003, 8.65, 5.25, 0)
	last := b.make(2003, 9.65, 5.25, 0)
	connect(first, from)
	connect(to, last)
	w := stripWire{from: stripPort{tip: from, inner: first}, to: stripPort{tip: to, inner: last, input: true}}
	obs, err := b.stripRouteObstacles(ctx)
	if err != nil || obs == nil {
		t.Fatalf("准备实物带索引失败 %v", err)
	}
	obs.trial = b.newStripBeltTrialIndex(ctx)
	if obs.trial == nil {
		t.Fatal("未能建立精确接线试排索引")
	}
	if len(b.escapeStripGrade(ctx, obs, w)) != 0 || b.stripPairOrganicLane() != stripPairProduct {
		t.Fatal("未勾选时触发限坡变体")
	}
	b.setting.DisableVerticalBelts = true
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if len(b.escapeStripGrade(canceled, obs, w)) != 0 || len(b.escapeStripGrade(ctx, nil, w)) != 0 {
		t.Fatal("取消或缺少占用证据时仍然换线")
	}
	ps := b.escapeStripGrade(ctx, obs, w)
	if len(ps) < 4 || ps[0] != from.a || ps[len(ps)-1] != to.a || !stripAxisAligned(ps) || !hubStreetRailTurns(ps) || !conveyorTemplateGradeClear(ps) {
		t.Fatalf("端头或行进方向不符 %v", ps)
	}
	maxZ := 0.
	for i := 1; i < len(ps); i++ {
		if ps[i-1].x == ps[i].x && ps[i-1].y == ps[i].y {
			t.Fatalf("出现原地升降 %v", ps)
		}
		maxZ = max(maxZ, ps[i].z)
	}
	if maxZ <= 0 {
		t.Fatal("未覆盖升降坡段")
	}
	if err = b.stripTrialError(ctx, w, ps); err != nil {
		t.Fatal(err)
	}
	if len(b.all) != 4 || first.output != from || from.output != nil || to.output != last {
		t.Fatal("试排污染端口或原始实体")
	}
}

// TestStripGradeOverhang 职责：按闭合板短边量取最远外伸。使用：检查正负两侧、空列表和平移。边界：不裁短路线或变更形状验收。
func TestStripGradeOverhang(t *testing.T) {
	for _, offset := range []float64{-9.5, 0, 14.25} {
		lo, hi := vector{-2, 1 + offset, 0}, vector{10, 9 + offset, 0}
		ps := []vector{{-3, offset - 4, 0}, {4, offset + 13, 2}, {25, offset + 2, 0}}
		if stripGradeOverhang(nil, lo, hi) != 0 || stripGradeOverhang(ps, lo, hi) != 5 || stripGradeOverhang(ps[1:], lo, hi) != 4 || stripGradeOverhang(ps[2:], lo, hi) != 0 {
			t.Fatal("短边外伸量错误", offset)
		}
	}
}
