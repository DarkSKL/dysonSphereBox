package build

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// cnPowerIndex 构造不依赖玩家存档的平面或球面补电场景。
func cnPowerIndex(ctx context.Context, planar bool, radius float64) *connectedPowerIndex {
	encoding := &surfaceEncoding{
		planar: planar, rootCoordinates: true, areas: []blueprint.Area{{}},
		latitudeOffsets: []int{0},
		plan:            &SurfacePlan{GridSegment: 200, LayoutWidth: 160, LayoutHeight: 160},
	}
	return &connectedPowerIndex{
		builder: &builder{generationCtx: ctx}, ctx: ctx, encoding: encoding,
		positions: map[vector]placement.Vector{}, rejected: map[vector]bool{}, coverRadius: radius,
	}
}

func cnPowerConsumer(t testing.TB, index *connectedPowerIndex, point vector) connectedPowerConsumer {
	t.Helper()
	world, err := index.world(point)
	if err != nil {
		t.Fatal(err)
	}
	return connectedPowerConsumer{center: point, world: world, number: 1, entity: &placed{record: blueprint.Building{ItemID: 2303}}}
}

func TestCNConnectedPowerDomainRegistration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		planar bool
		unique int
		fine   bool
	}{
		{"七个合法点后继续细化", false, 7, true},
		{"八个合法点无需细化", false, 8, false},
		{"超过八个继续登记", false, 9, false},
		{"平面无细化", true, 7, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := cnPowerIndex(t.Context(), tc.planar, 10)
			center := vector{30, 30, 0}
			rejected := vector{29, 30, 0}
			second := cnPowerConsumer(t, index, vector{30, 31, 0})
			// 在拒绝点上放置已有感应塔，实际通过塔距窄相位拒绝。
			old := &placed{record: blueprint.Building{ItemID: 2201}}
			world, err := index.world(rejected)
			if err != nil {
				t.Fatal(err)
			}
			index.cells = map[[2]int][]int{connectedPowerObstacleCell(world[0], world[2]): {0}}
			index.obstacles = []connectedPowerObstacle{{entity: old}}
			index.poleWorlds = map[*placed]placement.Vector{old: world}
			index.rejected[vector{29, 31, 0}] = true
			first := cnPowerConsumer(t, index, center)
			// A 的近处格点与 B 有交集，两次枚举必须独立去重。
			offsets := []vector{{-1, 0, 0}, {0, 0, 1}, {0, 130, 0}}
			var want []vector
			for i := 0; i < tc.unique; i++ {
				offset := vector{3 + float64(i)/4, 0, 0}
				offsets = append(offsets, offset, offset)
				want = append(want, vector{center.x + offset.x, center.y, 0})
			}
			solver, err := newConnectedPowerSolver(index, []connectedPowerConsumer{first, first, second}, offsets)
			if err != nil {
				t.Fatal(err)
			}
			if !index.rejected[rejected] {
				t.Fatal("塔距窄相位未拒绝现有塔位")
			}
			var points []vector
			for _, choice := range solver.choices {
				points = append(points, choice.point)
			}
			if len(points) < len(want) || !slices.Equal(points[:len(want)], want) {
				t.Fatalf("登记顺序或合法点数量失配: %v, want prefix %v", points, want)
			}
			if tc.fine && len(points) <= 2*tc.unique || !tc.fine && len(points) != 2*tc.unique {
				t.Fatalf("细化分支或最终登记数量失配: fine=%v points=%d", tc.fine, len(points))
			}
			if len(solver.domains) != 2 {
				t.Fatalf("耗电中心去重异常: %d", len(solver.domains))
			}
			for domainNumber, domain := range solver.domains {
				var wantValues []int
				for i, choice := range solver.choices {
					delta := choice.world.Sub(domain.consumer.world)
					if delta.Dot(delta) <= (index.coverRadius-1e-4)*(index.coverRadius-1e-4) {
						wantValues = append(wantValues, i)
					}
				}
				got := slices.Clone(domain.values)
				slices.Sort(got)
				if !slices.Equal(got, wantValues) || domain.remaining != len(wantValues) {
					t.Fatalf("共享域 %d: got %v, want %v", domainNumber, got, wantValues)
				}
			}
		})
	}
}

func TestCNConnectedPowerDomainErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	index := cnPowerIndex(ctx, false, 8)
	_, err := newConnectedPowerSolver(index, []connectedPowerConsumer{{}}, []vector{{}})
	var failure *blueprint.Error
	if !errors.As(err, &failure) || failure.Code != "GEN_E_TIMEOUT" ||
		failure.Message != "蓝图生成已取消或超过总截止时间：直连约束静态合法域" {
		t.Fatalf("first cancellation: %v", err)
	}
	index = cnPowerIndex(t.Context(), false, 8)
	consumer := cnPowerConsumer(t, index, vector{30, 30, 0})
	index.encoding.plan.GridSegment = 199
	_, err = newConnectedPowerSolver(index, []connectedPowerConsumer{consumer}, []vector{{-200, 0, 0}, {1, 0, 0}})
	if !errors.As(err, &failure) || failure.Code != "GEN_E_SURFACE_UNVERIFIED" {
		t.Fatalf("first projection error: %v", err)
	}
}
