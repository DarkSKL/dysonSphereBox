package planet

// 文件职责：核对普通矿机的出带跨度、大矿机各朝向的带链及容量。使用：采矿接驳回归。边界：原版实贴另按真实存档核验。

import (
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// TestOrdinaryMinerBeltSpanAt2501 职责：复现 2501 星北极普通矿机首段超长；使用：矿口接驳回归；边界：首节与塔端保持原位，仅补中间整数格。
func TestOrdinaryMinerBeltSpanAt2501(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	latStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	latitude := 241 * float64(latStep)
	lonStep, _ := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
	step := float64(lonStep)
	p := Position{Latitude: latitude, Longitude: -16 * step}
	miner := Object{First: p, Second: p, Item: 1002, Building: blueprint.Building{
		ItemID: 2301, ModelIndex: 57, Yaw: -90, Yaw2: -90, InputObjIdx: -1, OutputObjIdx: -1}}
	req := Request{PlanetID: 2501, TerrainKnown: true}
	options := ProductionOptions{Setting: build.Setting{BeltLv: 1}}
	route, capacity := req.minerTransport(miner, options, obstacleIndex{}, obstacleIndex{}, catalog, false, -90, step)
	if len(route) != 15 || capacity != 360 || route[3].First.Longitude != p.Longitude-2*step || route[4].First.Longitude != p.Longitude-3*step {
		t.Fatalf("首节与原第二节未按整数格补带：带数 %d，流量 %.0f", len(route)-2, capacity)
	}
	req.Objects = route
	if _, err := Build(t.Context(), req); err != nil {
		t.Fatal(err)
	}
}

// TestLargeMinerBeltOutlets 检查三条可独立追踪的传送带；一边或两边遇到障碍时只启用实际连通的槽位。
func TestLargeMinerBeltOutlets(t *testing.T) {
	catalog, err := placement.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	step, err := geometry.PasteLongitudeStep32(0, geometry.Vanilla200)
	if err != nil {
		t.Fatal(err)
	}
	for _, heading := range []struct{ yaw, slot int }{{0, 7}, {90, 4}, {180, 1}, {270, 10}} {
		options := ProductionOptions{Setting: build.Setting{BeltLv: 1}, multiBeltMining: true}
		miner := Object{Item: 1006, Building: blueprint.Building{Index: 17, ItemID: 2316, ModelIndex: 256, Yaw: float32(heading.yaw), Parameters: make([]int32, 2048)}}
		miner.Building.Parameters[196], miner.Building.Parameters[197] = 1, 1
		var clear obstacleIndex
		req := Request{}
		base, cap := req.minerTransport(miner, options, clear, clear, catalog, true, float64(heading.yaw), float64(step))
		if cap != 360 {
			t.Fatalf("方向 %d 缺少中心黄带", heading.yaw)
		}
		check := func(want []int, obstacles []Obstacle, demand float64) []Object {
			t.Helper()
			route, count := req.addMinerSideBelts(copyMineObjects(base), newObstacleIndex(obstacles), clear, catalog, demand, cap)
			chain := len(base) - 2
			if count != len(want) || len(route) != 2+chain*count {
				t.Fatalf("方向 %d 接通 %d 条，需要 %v", heading.yaw, count, want)
			}
			var used [3]bool
			for lane, port := range want {
				start := 2 + lane*chain
				head, tail := route[start].Building, route[start+chain-1].Building
				slot := heading.slot + port - 1
				if head.InputObjIdx != miner.Building.Index || int(head.InputFromSlot) != port || tail.OutputObjIdx != route[1].Building.Index || int(tail.OutputToSlot) != slot {
					t.Fatalf("方向 %d 的口 %d 未接入塔口 %d", heading.yaw, port, slot)
				}
				for i := start; i < start+chain; i++ {
					b := route[i].Building
					if b.Index != miner.Building.Index+int32(i) || b.ItemID != 2001 ||
						i+1 < start+chain && (b.OutputObjIdx != b.Index+1 || b.OutputToSlot != 1 || b.OutputFromSlot != 0) {
						t.Fatalf("方向 %d 第 %d 条带在建筑 %d 中断", heading.yaw, lane, b.Index)
					}
				}
				used[port] = true
				if route[0].Building.Parameters[193+4*port] != 1 || route[1].Building.Parameters[192+4*slot] != 2 {
					t.Fatalf("方向 %d 未启用矿口 %d 和塔口 %d", heading.yaw, port, slot)
				}
			}
			for port, active := range used {
				if actual := route[0].Building.Parameters[192+4*port] == 1; actual != active {
					t.Fatalf("矿口 %d 配置与连通性不一致", port)
				}
			}
			return route
		}
		all := check([]int{1, 0, 2}, nil, 1080)
		check([]int{1, 0}, nil, 450)
		line := len(base) - 2
		left := Obstacle{Position: all[2+line+line/2].First, Radius: .12}
		right := Obstacle{Position: all[2+2*line+line/2].First, Radius: .12}
		check([]int{1, 2}, []Obstacle{left}, 1080)
		check([]int{1}, []Obstacle{left, right}, 1080)
		c := all[2].First
		for _, p := range []Position{all[2+line].First, all[2+2*line].First} {
			spacing := 200 * math.Hypot((p.Longitude-c.Longitude)*math.Cos(c.Latitude), p.Latitude-c.Latitude)
			if math.Abs(spacing-1.258) > .001 {
				t.Fatalf("方向 %d 侧口间距为 %g 米", heading.yaw, spacing)
			}
		}
	}
}
