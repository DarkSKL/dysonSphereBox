package build

// 文件职责：验证共享货路裁掉自然尾段后的物理来源和消费者记录。
// 使用：直连模式共享供料回归。
// 边界：仅构造最小实体和连接，不替代完整产能及球面复核。

import (
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestDenseTransportCommittedTail 职责：确认共享物理来源、两份消费者路径和实际带节点同步。
// 使用：已提交的供料网络裁掉出料爪后方的无用尾段时。
// 边界：若另一条真实货路仍引用尾段，所有记录都应保留它。
// 逻辑流：1. 搭建一源两路 => 2. 分别设置有无额外引用 => 3. 执行裁尾并核对各实体引用。
func TestDenseTransportCommittedTail(t *testing.T) {
	for _, required := range []bool{false, true} {
		// belt 职责：创建可独立比较的带节点。使用：搭建最小供料网络。边界：不依赖布局编号或物品流速。
		belt := func() *placed { return &placed{record: blueprint.Building{ItemID: 2001}} }
		head, put, tail, one, two := belt(), belt(), belt(), belt(), belt()
		connect(tail, put)
		connect(put, head)
		arm := &placed{record: blueprint.Building{ItemID: 2011}, output: put}
		sourceLine := &line{output: []*placed{head, put, tail}, all: []*placed{head, put, tail, arm}}
		row := &transportRow{line: sourceLine}
		source := &transportRoute{from: row, start: head, sharedPath: []*placed{put, tail}}
		// member 职责：复制源前缀并拼接输入负载。使用：模拟已提交的消费者。边界：各份路径不得共用切片底层数组。
		member := func(next *placed) *transportRoute {
			return &transportRoute{from: row, start: head, end: next, sharedPath: append(slices.Clone(source.sharedPath), next)}
		}
		a, b := member(one), member(two)
		canonical := []*transportRoute{a, b}
		row.outputs = canonical
		net := &denseMaterialNetworkPlan{committed: true, physical: []*transportRoute{source}, canonical: canonical, members: map[*transportRoute][]*transportRoute{source: canonical}}
		work := builder{transportRoutes: canonical, denseMaterialNetworks: net, all: []*placed{head, put, tail, one, two, arm}}
		if required {
			// 另一条真实路径占用末端时，源和两份负载都要保留。
			a.path = []*placed{tail}
		}
		if err := work.trimConnectedTails(); err != nil {
			t.Fatal(err)
		}
		prefix := []*placed{put}
		if required {
			prefix = append(prefix, tail)
		}
		if !slices.Equal(source.sharedPath, prefix) || !slices.Equal(a.sharedPath, append(slices.Clone(prefix), one)) || !slices.Equal(b.sharedPath, append(slices.Clone(prefix), two)) {
			t.Fatalf("末端必要=%t，源公共前缀与两份消费者的路径不一致", required)
		}
		if !slices.Equal(sourceLine.output, append([]*placed{head}, prefix...)) || slices.Contains(work.all, tail) != required || slices.Contains(sourceLine.all, tail) != required || arm.output != put || put.output != head {
			t.Fatalf("末端必要=%t，实物出料轨或分拣器丢失", required)
		}
	}
}
