package industryplan

import (
	"errors"
	"fmt"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestLocalFleetRepair 核对纯矿星分流、制造工序选货及单星边界；所有修复仍只是待验证分工。
func TestLocalFleetRepair(t *testing.T) {
	const ore = 1002
	issue := fmt.Errorf("施工核验：%w", &LocalFleetError{ItemID: ore, Required: 160, Capacity: 100, Err: errors.New("无人机位不足")})
	ids := []int64{101, 102}
	planets := map[int64]Planet{101: {ID: 101, Buildable: true}, 102: {ID: 102, Buildable: true}}
	site := PlanetPlan{PlanetID: 101, Mines: []Mine{{ItemID: ore, RatePerMinute: 900}},
		Ports: []Port{{ItemID: ore, Kind: "export", RatePerMinute: 580}, {ItemID: ore, Kind: "export", RatePerMinute: 220}}}
	book := Result{Planets: []PlanetPlan{site}}
	original := assignment{sourceLimits: map[resourceSite]float64{{101, 1001}: 400}}
	next, ok := repairAssignment(original, book, 101, issue, planets, ids)
	if !ok || next.sourceLimits[resourceSite{101, ore}] != 600 || len(original.sourceLimits) != 1 || next.sourceLimits[resourceSite{101, 1001}] != 400 {
		t.Fatalf("纯矿工地没有单独分流超载物料：%+v", next.sourceLimits)
	}
	if _, ok := repairAssignment(original, book, 101, issue, planets, ids[:1]); ok {
		t.Fatal("单个可建工地没有可改派的货源")
	}
	site.Mines, site.Ports = nil, nil
	site.BlockIDs = []string{"large", "ore"}
	site.Plan.Productions = []quant.Production{{MachineCount: 32}, {MachineCount: 4, Inputs: []quant.ItemRate{{ItemID: ore, RatePerMinute: 180}}}}
	book.Planets[0] = site
	next, ok = repairAssignment(original, book, 101, issue, planets, ids)
	if !ok || next.moves["ore"] != 102 || next.moves["large"] != 101 {
		t.Fatalf("未迁移实际占用塔口的工序：%+v", next.moves)
	}
	book.Planets = append(book.Planets, PlanetPlan{PlanetID: 102, Power: &PowerPlan{RequiredMW: 40}})
	power := &PowerLoadError{RequiredMW: 50, Err: errors.New("另一工地欠电")}
	if _, batch := layoutBatchFailure([]siteLayoutCheck{{input: site, err: issue}, {input: book.Planets[1], err: power}}); batch == nil {
		t.Fatal("未返回同批施工约束")
	} else {
		var combined *siteFeedbackBatch
		if !errors.As(batch, &combined) || len(combined.others) != 1 {
			t.Fatalf("物流与供电反馈没有合并：%v", batch)
		}
	}
	adjusted, ok := repairAssignment(next, book, 102, power, planets, ids)
	if !ok || adjusted.moves["ore"] != 102 || adjusted.powerMultipliers[102] != 1.25 {
		t.Fatalf("同批补电丢失了已改派的物料工序：%+v", adjusted)
	}
	book.Planets = append(book.Planets, PlanetPlan{PlanetID: 103, Power: &PowerPlan{RequiredMW: 20}})
	batch := &siteFeedbackBatch{first: issue, others: []siteFailure{{102, power}, {103, &PowerLoadError{RequiredMW: 30}}}}
	adjusted, ok = repairMeasuredBatchPower(original, book, 101, batch)
	if !ok || len(adjusted.sourceLimits) != 1 || adjusted.moves["ore"] != 101 ||
		adjusted.powerMultipliers[102] != 1.25 || adjusted.powerMultipliers[103] != 1.5 {
		t.Fatalf("混合返工失败时应能单独复用全部实测供电：%+v", adjusted)
	}
	trace := repairTrace(issue)
	if trace.Reason != "local-fleet" || trace.ItemID != ore || trace.DroneBudget != 160 || trace.DroneCapacity != 100 {
		t.Fatalf("物流时间线没有保留真实机位数：%+v", trace)
	}
}
