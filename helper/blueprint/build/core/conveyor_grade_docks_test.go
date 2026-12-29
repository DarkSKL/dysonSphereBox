package build

// 文件职责：核验缓坡布线之前的独占机轨择向与固定端保护。
// 使用：从生产侧的真实输出指针、分拣器和物料标注构造正反例。
// 边界：不对具体配方或产品编号做布局断言，完整产能和碰撞仍由成图复验。

import (
	"slices"
	"testing"
)

// TestConveyorGradeDocks 职责：箱塔布局中，只能对已证明独占的内轨切换出线端。
// 使用：验证原端背向目标时的换端、缩短和标注迁移。边界：未开启限制、偏移采样、监测和共轨均保持原向。
func TestConveyorGradeDocks(t *testing.T) {
	for _, scenario := range []string{"independent", "default", "offset", "monitor", "shared", "mixed", "fixed"} {
		t.Run(scenario, func(t *testing.T) {
			b, r, track, arms := conveyorRailFixture(false)
			b.directBoundaryUnits = b.prepareDenseFlyBoundaryUnits
			b.setting.DisableVerticalBelts = true
			r.boundary = nil
			r.edge.FlowKind = "internal"
			r.to = &transportRow{line: &line{}}
			head, inner := b.make(2001, -1, 0, 0), b.make(2001, -2, 0, 0)
			r.end = head
			connect(head, inner)
			switch scenario {
			case "default":
				b.setting.DisableVerticalBelts = false
			case "offset":
				arms[0].record.OutputOffset = 1
			case "monitor":
				b.setting.EnableFlowMonitor = true
			case "mixed":
				b.setting.UseMixed = true
			case "shared":
				b.transportRoutes = append(b.transportRoutes, &transportRoute{placedJoin: true, sharedPath: []*placed{track[1]}})
			case "fixed":
				r.boundary = head
			}
			before := slices.Clone(b.all)
			b.selectConveyorDocks(t.Context())
			if head.output != inner || r.end != head || arms[0].output != track[1] || arms[1].output != track[2] {
				t.Fatal("误改了既有设备接头或分拣器的服务点")
			}
			if scenario != "independent" {
				if !slices.Equal(before, b.all) || r.start != track[0] || track[1].output != track[0] || track[0].output != nil {
					t.Fatal("受保护的端口被换向或收缩")
				}
				return
			}
			if r.start == track[0] || r.start.output != nil || r.path[0] != r.start || track[1].output != track[2] || len(r.start.record.Parameters) != 2 || track[2].productionRate == nil {
				t.Fatal("独占轨换向后，端口、真实物料路径或产量标注未同步")
			}
		})
	}
}
