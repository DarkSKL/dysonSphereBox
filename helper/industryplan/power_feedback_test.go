package industryplan

// 文件职责：核对实装负荷反馈后的原星补电与燃料闭合；使用：规划修复回归；边界：合成反馈只验证修复策略，实物负荷由蓝图生成器核对。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

// TestLocalFuelRetainsAnEqualPartOfOutboundCoal 职责：抵消等量煤矿出入航线；使用：燃料配平回归；边界：燃料不足或不同货种时仍由实际运输补足。
func TestLocalFuelRetainsAnEqualPartOfOutboundCoal(t *testing.T) {
	const fromID, toID, coal, oil = 802, 2401, 1006, 1007
	from := &location{planet: Planet{ID: fromID}, balance: map[int]float64{coal: -1320}, fleet: 7,
		plan: PlanetPlan{OutboundVesselMW: 49, Ports: []Port{
			{Kind: "mining", ItemID: coal, RatePerMinute: 1260},
			{Kind: "power-fuel", ItemID: coal, RatePerMinute: 1320},
			{Kind: "export", ItemID: coal, PeerPlanetID: toID, RatePerMinute: 1260},
			{Kind: "export", ItemID: oil, PeerPlanetID: toID, RatePerMinute: 30},
		}}}
	to := &location{planet: Planet{ID: toID}, balance: map[int]float64{coal: 1500}, plan: PlanetPlan{
		Ports: []Port{{Kind: "import", ItemID: coal, PeerPlanetID: fromID, RatePerMinute: 1260}},
	}}
	oilRoute := Route{FromPlanetID: fromID, ToPlanetID: toID, ItemID: oil, RatePerMinute: 30, VesselLoad: 1, VesselPowerMW: 4}
	c := candidate{world: map[int64]*location{fromID: from, toID: to}, result: Result{Routes: []Route{
		{FromPlanetID: fromID, ToPlanetID: toID, ItemID: coal, RatePerMinute: 1260, VesselLoad: 6, VesselPowerMW: 45, WarperRatePerMinute: 4.2},
		oilRoute,
	}}}
	c.retainLocalFuel(coal)
	if from.balance[coal] != -60 || to.balance[coal] != 240 || from.fleet != 1 || from.plan.OutboundVesselMW != 4 ||
		!reflect.DeepEqual(c.result.Routes, []Route{oilRoute}) || len(to.plan.Ports) != 0 || len(from.plan.Ports) != 3 {
		t.Fatalf("抵消后净流、飞船、用电与塔口不守恒：路线 %+v，始发 %+v，接收 %+v", c.result.Routes, from, to)
	}
	if from.plan.Ports[0].RatePerMinute != 1260 || from.plan.Ports[1].RatePerMinute != 1320 {
		t.Fatal("矿源或燃料份额被误减")
	}
}

// TestLocalFuelResidualPorts 核对燃料全额抵消后的舍入尾差、真实的小额运输和仍需履约的库存。
func TestLocalFuelResidualPorts(t *testing.T) {
	const item, fromID, toID, sent = 1803, 2602, 1201, 70.2
	for _, residual := range []float64{2.6361135496699717e-12, 2e-6} {
		from := &location{planet: Planet{ID: fromID}, balance: map[int]float64{item: residual - sent}, fleet: 1,
			plan: PlanetPlan{OutboundVesselMW: 2, Ports: []Port{{Kind: "export", ItemID: item, PeerPlanetID: toID, RatePerMinute: sent}}}}
		to := &location{planet: Planet{ID: toID}, balance: map[int]float64{item: sent},
			plan: PlanetPlan{Ports: []Port{{Kind: "import", ItemID: item, PeerPlanetID: fromID, RatePerMinute: sent, StorageItems: 12}}}}
		c := candidate{world: map[int64]*location{fromID: from, toID: to}, result: Result{Routes: []Route{{
			FromPlanetID: fromID, ToPlanetID: toID, ItemID: item, RatePerMinute: sent, VesselLoad: 1, VesselPowerMW: 2, WarperRatePerMinute: 3,
		}}}}
		c.retainLocalFuel(item)
		if len(to.plan.Ports) != 1 || to.plan.Ports[0].StorageItems != 12 {
			t.Fatal("扣流量时丢失入库义务")
		}
		if residual < quant.FlowTolerance(0, 0) {
			if len(c.result.Routes) != 0 || len(from.plan.Ports) != 0 || to.plan.Ports[0].RatePerMinute != 0 || from.fleet != 0 || from.plan.OutboundVesselMW != 0 {
				t.Fatal("数值尾差仍占用燃料航线", c.result.Routes)
			}
		} else if len(c.result.Routes) != 1 || len(from.plan.Ports) != 1 || math.Abs(c.result.Routes[0].RatePerMinute-residual) > 1e-12 ||
			from.plan.Ports[0].RatePerMinute != to.plan.Ports[0].RatePerMinute || to.plan.Ports[0].RatePerMinute != c.result.Routes[0].RatePerMinute || from.fleet <= 0 || from.plan.OutboundVesselMW <= 0 {
			t.Fatal("实际未抵扣的小额燃料没有保留供需与运输", c.result.Routes)
		}
	}
}

// TestMiningPowerFailureReusesMatchingContract 职责：复用交替修复中的真实缺电；使用：逐星施工回归；边界：不同航线、制造或取消没有本次回执。
func TestMiningPowerFailureReusesMatchingContract(t *testing.T) {
	ctx, timing := WithLayoutMetrics(t.Context())
	ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	base := PlanetPlan{PlanetID: 802, Power: &PowerPlan{Count: 22, PowerMW: 47.52}}
	next := base
	next.Power = &PowerPlan{Count: 25, PowerMW: 54}
	changed := base
	changed.OutboundVesselMW = 0.01
	factory := changed
	factory.Plan.Productions = []quant.Production{{RecipeID: 1, MachineCount: 1}}
	var calls int
	validate := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		calls++
		return PlanetActual{}, &PowerLoadError{RequiredMW: site.Power.PowerMW + 1, Err: errors.New("待补电")}
	}
	for _, site := range []PlanetPlan{base, next, base, next, changed, factory, factory} {
		item := Result{Planets: []PlanetPlan{site}}
		id, err := verifyCandidate(ctx, &item, Result{}, assignment{}, World{}, validate, func(Progress) {})
		var power *PowerLoadError
		if id != 802 || !errors.As(err, &power) || power.RequiredMW != site.Power.PowerMW+1 || len(item.Actuals) != 0 {
			t.Fatalf("存在未验证的供电缺口：星球 %d，错误 %v，施工回执 %v", id, err, item.Actuals)
		}
	}
	if calls != 5 || timing.Rebuilds != 5 || timing.Reuses != 2 {
		t.Fatalf("应重建五份并准确复用两份，实际 %d 次，%+v", calls, timing)
	}
}

// TestKnownSerialPowerRejectionDefersNewWork 验证已证欠电的工批只归还已知回执。
// 使用：同一合同迁仓或补电后的串行核验；边界：换过容量的矿星与未建厂星都须重新施工。
func TestKnownSerialPowerRejectionDefersNewWork(t *testing.T) {
	ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
	ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	ctx = context.WithValue(ctx, verifiedLayoutsKey{}, map[int64]verifiedLayout{})
	policy := assignment{powerMultipliers: map[int64]float64{1: 1.1}}
	var calls []int64
	check := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		calls = append(calls, site.PlanetID)
		if p := site.Power; p != nil && p.PowerMW < 120 {
			return PlanetActual{}, &PowerLoadError{RequiredMW: 120, MeasuredLayout: true, Err: errors.New("矿星实装欠电")}
		}
		return PlanetActual{Power: site.Power}, nil
	}
	book := Result{Planets: []PlanetPlan{{PlanetID: 1, Power: &PowerPlan{PowerMW: 100}},
		{PlanetID: 2, Power: &PowerPlan{PowerMW: 110}}, {PlanetID: 3}}}
	verify := func() error {
		calls = nil
		_, err := verifyCandidate(ctx, &book, Result{}, policy, World{LayoutWorkers: 1}, check, func(Progress) {})
		return err
	}
	var batch *siteFeedbackBatch
	if err := verify(); !errors.As(err, &batch) || len(batch.others) != 1 || len(calls) != 3 {
		t.Fatalf("首轮应实查三个工地并收到两份欠电：%v，%v", calls, err)
	}
	factory := PlanetPlan{PlanetID: 4, Plan: quant.Result{MachineCount: 32, Productions: []quant.Production{{MachineCount: 32}}}}
	book.Planets = append([]PlanetPlan{factory}, book.Planets...)
	var early *earlySiteFeedback
	if err := verify(); !errors.As(err, &early) || !errors.As(err, &batch) ||
		len(batch.others) != 1 || batch.others[0].planetID != 2 || len(calls) != 0 {
		t.Fatalf("相同欠电合同应合并退回并暂缓新厂：%v，%v", calls, err)
	}
	if _, ok := book.Actuals[3]; !ok || len(book.Actuals) != 1 {
		t.Fatalf("只应保留原先通过的工地：%v", book.Actuals)
	}
	policy.completeFeedback = true
	book.Planets = append(book.Planets[1:], factory)
	if err := verify(); errors.As(err, &early) || !errors.As(err, &batch) ||
		len(batch.others) != 1 || !reflect.DeepEqual(calls, []int64{4}) {
		t.Fatalf("完整反馈应越过两份实测欠电并核验后面的新厂：%v，%v", calls, err)
	}
	policy.completeFeedback = false
	book.Planets[3].PlanetID = 5
	for i := 0; i <= 1; i++ {
		book.Planets[i].Power = &PowerPlan{PowerMW: 150}
	}
	if err := verify(); err != nil || !reflect.DeepEqual(calls, []int64{1, 2, 5}) || len(book.Actuals) != 4 {
		t.Fatalf("补电后必须实查新工地及新电源：%v，%v", calls, err)
	}
}

// TestMixedSerialPowerFeedbackKeepsOrder 保留混合退件前尚未检查的工地。
// 使用：同批既有估算欠电又有实测欠电；边界：估算不能触发实装欠电的提前报价。
func TestMixedSerialPowerFeedbackKeepsOrder(t *testing.T) {
	estimated := &PowerLoadError{RequiredMW: 120, Err: errors.New("估算欠电")}
	measured := &PowerLoadError{RequiredMW: 130, MeasuredLayout: true, Err: errors.New("实装欠电")}
	ctx := context.WithValue(t.Context(), batchSourceSurveyKey{}, true)
	ctx = context.WithValue(ctx, siteCheckStatsKey{}, map[int64]siteCheckStats{})
	policy := assignment{powerMultipliers: map[int64]float64{2: 1.1}}
	var calls []int64
	check := func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		calls = append(calls, site.PlanetID)
		switch site.PlanetID {
		case 2:
			return PlanetActual{}, estimated
		case 3:
			return PlanetActual{}, measured
		}
		return PlanetActual{}, nil
	}
	book := Result{Planets: []PlanetPlan{{PlanetID: 3}, {PlanetID: 2}}}
	verify := func() (int64, error) {
		calls = nil
		return verifyCandidate(ctx, &book, Result{}, policy, World{LayoutWorkers: 1}, check, func(Progress) {})
	}
	if _, err := verify(); err == nil || !reflect.DeepEqual(calls, []int64{3, 2}) {
		t.Fatalf("首轮应实查两份不同来源的退件：%v，%v", calls, err)
	}
	book.Planets = []PlanetPlan{{PlanetID: 1}, {PlanetID: 2}, {PlanetID: 3}}
	id, err := verify()
	var early *earlySiteFeedback
	if id != 2 || !errors.Is(err, estimated) || errors.As(err, &early) || !reflect.DeepEqual(calls, []int64{1}) {
		t.Fatalf("应先实查前一工地，再按原顺序处理估算退件：%v，%d，%v", calls, id, err)
	}
}

// TestPowerLoadFeedbackPreservesAssignment 职责：按上一轮估算递增倍率并固定当前全部制造块；使用：多星分工回归；边界：不污染原候选映射。
func TestPowerLoadFeedbackPreservesAssignment(t *testing.T) {
	policy := assignment{center: 101, strategy: 2,
		moves: map[string]int64{"a": 101}, changed: map[string]bool{"a": true},
		fullFactories: map[int64]bool{102: true}, excludedSources: map[resourceSite]bool{{planetID: 103, itemID: 1006}: true},
		powerMultipliers: map[int64]float64{101: 1.2, 102: 2.5}}
	previous := Result{Planets: []PlanetPlan{
		{PlanetID: 101, BlockIDs: []string{"a", "b"}, Power: &PowerPlan{RequiredMW: 144}},
		{PlanetID: 102, BlockIDs: []string{"c"}},
	}}
	rootCause := errors.New("实装负荷为 156.456 MW，供电 144 MW")
	feedback := &PowerLoadError{RequiredMW: 156.456, Err: rootCause}
	cause := fmt.Errorf("逐星复核：%w", feedback)
	if feedback.Error() != rootCause.Error() || !errors.Is(cause, rootCause) {
		t.Fatal("负荷反馈丢失原始错误")
	}
	got, ok := repairAssignment(policy, previous, 101, cause, nil, nil)
	if !ok || math.Abs(got.powerMultipliers[101]-1.2*156.456/144) > 1e-12 || got.powerMultipliers[102] != 2.5 {
		t.Fatalf("未按前轮负荷递增本星倍率：%+v，%t", got.powerMultipliers, ok)
	}
	if !reflect.DeepEqual(got.moves, map[string]int64{"a": 101, "b": 101, "c": 102}) {
		t.Fatalf("补电迁移或遗漏了既有制造块：%v", got.moves)
	}
	if got.center != policy.center || got.strategy != policy.strategy || !reflect.DeepEqual(got.changed, policy.changed) || !reflect.DeepEqual(got.fullFactories, policy.fullFactories) || !reflect.DeepEqual(got.excludedSources, policy.excludedSources) {
		t.Fatal("负荷反馈修改了其他分工条件")
	}
	if policy.powerMultipliers[101] != 1.2 || len(policy.moves) != 1 {
		t.Fatal("修复污染了原候选映射")
	}
	for _, old := range []float64{0, .5, 1} {
		policy.powerMultipliers[101] = old
		got, ok := repairAssignment(policy, previous, 101, cause, nil, nil)
		if !ok || math.Abs(got.powerMultipliers[101]-156.456/144) > 1e-12 {
			t.Fatalf("旧倍率 %g 未从 1 起算：%v，%t", old, got.powerMultipliers, ok)
		}
	}
}

// TestPowerLoadFeedbackRejectsNonIncreasing 职责：结束无效或不增大的负荷修复；使用：防止重复反馈与错误制造迁移；边界：保留正常容量失败的独立修复路径。
func TestPowerLoadFeedbackRejectsNonIncreasing(t *testing.T) {
	for _, tc := range []struct {
		name           string
		required, base float64
		old            float64
		missingPower   bool
		missingSite    bool
	}{
		{name: "equal", required: 144, base: 144},
		{name: "lower", required: 100, base: 144},
		{name: "negative", required: -1, base: 144},
		{name: "nan", required: math.NaN(), base: 144},
		{name: "infinite", required: math.Inf(1), base: 144},
		{name: "zero-base", required: 150},
		{name: "nan-base", required: 150, base: math.NaN()},
		{name: "infinite-base", required: 150, base: math.Inf(1)},
		{name: "nan-multiplier", required: 150, base: 144, old: math.NaN()},
		{name: "infinite-multiplier", required: 150, base: 144, old: math.Inf(1)},
		{name: "overflow", required: math.MaxFloat64, base: 1, old: 2},
		{name: "missing-power", required: 150, base: 144, missingPower: true},
		{name: "missing-site", required: 150, base: 144, missingSite: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := assignment{center: 101, moves: map[string]int64{"a": 101}, powerMultipliers: map[int64]float64{101: tc.old}}
			site := PlanetPlan{PlanetID: 101, BlockIDs: []string{"a"}, Power: &PowerPlan{RequiredMW: tc.base},
				Plan: quant.Result{Productions: []quant.Production{{MachineCount: 10}}}}
			if tc.missingPower {
				site.Power = nil
			}
			previous := Result{Planets: []PlanetPlan{site}}
			if tc.missingSite {
				previous.Planets = nil
			}
			planets := map[int64]Planet{101: {ID: 101}, 102: {ID: 102, Position: [3]float64{100, 0, 0}}}
			cause := fmt.Errorf("复核：%w", &PowerLoadError{RequiredMW: tc.required, Err: errors.New("负荷反馈")})
			for repeat := 0; repeat < 3; repeat++ {
				got, ok := repairAssignment(policy, previous, 101, cause, planets, []int64{101, 102})
				if ok || !reflect.DeepEqual(got.moves, policy.moves) || math.Float64bits(got.powerMultipliers[101]) != math.Float64bits(tc.old) {
					t.Fatalf("第 %d 次无效反馈仍修复或迁移：%+v，%t", repeat+1, got, ok)
				}
				policy = got
			}
		})
	}
}

// TestPowerLoadFeedbackReplansFuelOnSamePlanet 职责：实装额外负荷同时补足电源、燃料制造和采矿；使用：完整规划入口回归；边界：成功回执只模拟蓝图复核，不替代设备落位测试。
func TestPowerLoadFeedbackReplansFuelOnSamePlanet(t *testing.T) {
	world := World{Planets: []Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true, Resources: []Resource{
			{ItemID: 1001, Kind: "solid", Count: 1000}, {ItemID: 1006, Kind: "solid", Count: 1000},
		}},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{1000, 0, 0}},
	}}
	req := Request{CenterPlanetID: 101, EnablePower: true, EnableFuel: true,
		Quant:  quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 240}}},
		Energy: EnergySettings{Default: EnergyChoice{Mode: "fixed", FacilityID: 2204, FuelItemID: 1109}}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var first *PlanetPlan
	var required float64
	var calls int
	result, err := Plan(ctx, req, world, func(_ context.Context, site PlanetPlan) (PlanetActual, error) {
		if site.PlanetID == 101 && site.Power != nil {
			calls++
			if first == nil {
				copy := site
				first = &copy
				required = site.Power.PowerMW + 4.32
			}
			if site.Power.PowerMW+1e-6 < required {
				return PlanetActual{}, &PowerLoadError{RequiredMW: required, Err: errors.New("加入实装分拣器后供电不足")}
			}
		}
		return PlanetActual{Ports: site.Ports, Power: site.Power}, nil
	}, nil)
	if err != nil || !result.Verified || result.Repairs != 1 || calls != 2 || first == nil {
		t.Fatalf("未一次补电完成复核：错误 %v，已验证 %t，修复 %d，调用 %d，状态 %s，说明 %v", err, result.Verified, result.Repairs, calls, result.Status, result.Warnings)
	}
	blocks := map[string]int64{}
	var final *PlanetPlan
	for i := range result.Planets {
		site := &result.Planets[i]
		if site.PlanetID == 101 {
			final = site
		}
		for _, blockID := range site.BlockIDs {
			blocks[blockID] = site.PlanetID
		}
		if site.PlanetID != 101 && len(site.Plan.Productions) > 0 {
			t.Fatalf("供电失败导致制造外迁：星球 %d，%v", site.PlanetID, site.BlockIDs)
		}
	}
	for _, blockID := range first.BlockIDs {
		if blocks[blockID] != 101 {
			t.Fatalf("原制造块 %s 被迁移或遗失：%v", blockID, blocks)
		}
	}
	if final == nil || final.Power == nil || final.Power.Count <= first.Power.Count || final.Power.FuelRatePerMinute <= first.Power.FuelRatePerMinute || final.Power.RequiredMW < required || final.Power.PowerMW < final.Power.RequiredMW {
		t.Fatalf("负荷反馈未补足本星电厂和燃料：初始 %+v，最终 %+v，要求 %g", first.Power, final, required)
	}
	fuelOutput, coalRate := 0.0, 0.0
	for _, production := range final.Plan.Productions {
		for _, output := range production.Outputs {
			if output.ItemID == 1109 {
				fuelOutput += output.RatePerMinute
			}
		}
		for _, input := range production.Inputs {
			if input.ItemID == 1109 {
				fuelOutput -= input.RatePerMinute
			}
		}
	}
	for _, mine := range final.Mines {
		if mine.ItemID == 1006 {
			coalRate += mine.RatePerMinute
		}
	}
	if fuelOutput+1e-6 < final.Power.FuelRatePerMinute || coalRate+1e-6 < final.Power.FuelRatePerMinute*2 || hasExternalKind(result, "fuel-input") || hasExternalKind(result, "grid-power") {
		t.Fatalf("新增燃料链未闭合：石墨产出 %g，煤矿 %g，燃料 %g，外供 %+v", fuelOutput, coalRate, final.Power.FuelRatePerMinute, result.External)
	}
}
