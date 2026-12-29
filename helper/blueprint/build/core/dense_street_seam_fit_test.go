package build

// 文件职责：核验独立低轨接缝的相位顺序、空间下界及试摆失败恢复。
// 使用：固定分数轨道模拟两组机器，末端没有提前接入外线。边界：不依赖具体配方、机器速度、实体编号或横向物流方向。

import (
	"math"
	"testing"
)

// denseStreetEndFixture 职责：构造节点净距合格但实轨首尾穿插的两组低轨。使用：顺向和反向端点识别。边界：未填入正式建筑模型，不得直接作为成品。
func denseStreetEndFixture() *denseStreet {
	makeGroup := func(xs ...float64) *line {
		var row []*placed
		for _, x := range xs {
			p := conveyorTestBelt(vector{x, 3, .125})
			p.b = p.a
			if len(row) > 0 {
				row[len(row)-1].output = p
			}
			row = append(row, p)
		}
		return &line{inputs: [][]*placed{row}, all: row}
	}
	return &denseStreet{groups: []*line{makeGroup(0, 1, 2), makeGroup(3.6, 2.6, 1.6)}, seams: []denseStreetSeam{{group: 0}, {group: 1, rotated: true}}}
}

// TestDenseStreetEndSeparation 职责：仅当真实直轨区间重合时对称收回端点。使用：先证明旧节点距离检测放行，再核准新接缝。
// 边界：不改非端部，不跨折排接缝，不改变错高、错位及没有内收空间的轨道。
func TestDenseStreetEndSeparation(t *testing.T) {
	s := denseStreetEndFixture()
	index := make(denseStreetNodeIndex)
	index.register(s.groups[0].all)
	if err := index.checkSeparation(s.groups[1].all); err != nil {
		t.Fatalf("样例应通过节点距离检查 %v", err)
	}
	end, head := s.groups[0].all[2], s.groups[1].all[2]
	shifts := denseStreetEndShifts(s)
	gap := (head.a.x + shifts[head] - end.a.x - shifts[end]) * planarGridLength
	if len(shifts) != 2 || shifts[head] <= 0 || shifts[head] != -shifts[end] || math.Abs(gap-(denseRouteNodeClearance+.005)) > 1e-9 {
		t.Fatalf("接缝端点没有按几何位置对称分配 %v，净距 %.9f", shifts, gap)
	}
	cases := []func(*denseStreet){
		func(s *denseStreet) { s.seams[1].street = 1 },
		func(s *denseStreet) { s.groups[1].all[2].a.z = .5 },
		func(s *denseStreet) { s.groups[1].all[2].a.y += .2 },
		func(s *denseStreet) { s.groups[0].all[1].a.x = 1.8 },
		func(s *denseStreet) { s.groups[1].all[2].a.x = 2.2 },
	}
	for i, change := range cases {
		candidate := denseStreetEndFixture()
		change(candidate)
		if len(denseStreetEndShifts(candidate)) != 0 {
			t.Fatalf("对照组 %d 错误移动", i)
		}
	}
}

// TestDenseStreetEndRestore 职责：试摆未通过完整验证时还原节点、锚点、取货目标和采样偏移。
// 使用：故意缺失模型触发编号失败。边界：验证失败不能留下已改坐标或错位的取料关系。
func TestDenseStreetEndRestore(t *testing.T) {
	s := denseStreetEndFixture()
	end, head := s.groups[0].all[2], s.groups[1].all[2]
	arm := &placed{input: head, densityCargo: denseCargoTarget{enabled: true, relative: vector{x: .12}}}
	arm.record.InputOffset = -4
	b := &builder{all: append(append(append([]*placed{}, s.groups[0].all...), s.groups[1].all...), arm)}
	b.fitDenseStreetSeams(t.Context(), s, &contourMeasurement{})
	if head.a.x != 1.6 || head.b.x != 1.6 || end.a.x != 2 || end.b.x != 2 || arm.input != head || arm.record.InputOffset != -4 || arm.densityCargo.relative.x != .12 {
		t.Fatal("接缝试摆失败后未还原原始约束")
	}
}
