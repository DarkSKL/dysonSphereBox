package industryplan

// 文件职责：核对燃料量化复用与单次求解结果；使用：分工回归；边界：矿源检查仍逐候选执行。

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestFuelQuantifierRechecksResources 职责：核对命中时仍解析当前候选矿源；使用：同任务重分工；边界：取消与诊断不会覆盖成功结果。
func TestFuelQuantifierRechecksResources(t *testing.T) {
	q := quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 6000}}}
	needs := []quant.ItemRate{{ItemID: 1109, RatePerMinute: 100}}
	fresh := q
	fresh.Targets = append([]quant.Target{q.Targets[0]}, quant.Target{ItemID: 1109, RatePerMinute: 100})
	unsplit, err := quant.Solve(t.Context(), fresh)
	if err != nil {
		t.Fatal(err)
	}
	want, err := SplitProductions(t.Context(), unsplit, 32)
	if err != nil {
		t.Fatal(err)
	}
	f := fuelQuantifier{request: q}
	calls := 0
	check := func(input quant.Result) error {
		calls++
		if !reflect.DeepEqual(input, unsplit) {
			t.Fatal("矿源检查收到的不是原始量化合同")
		}
		return nil
	}
	if got, err := f.resolve(t.Context(), needs, check); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("首次切块与原路径不同：%v", err)
	}
	failure := errors.New("新候选矿源不可读")
	if _, err := f.resolve(t.Context(), needs, func(input quant.Result) error {
		check(input)
		return failure
	}); !errors.Is(err, failure) {
		t.Fatalf("缓存命中时漏掉当前候选的资源错误：%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := f.resolve(ctx, needs, func(input quant.Result) error {
		check(input)
		cancel()
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("资源检查期间取消后不应返回缓存合同：%v", err)
	}
	if got, err := f.resolve(t.Context(), needs, check); err != nil || !reflect.DeepEqual(got, want) || calls != 4 || len(f.entries) != 1 {
		t.Fatalf("资源错误或取消影响后续候选：资源调用 %d 次，缓存 %d 项，%v", calls, len(f.entries), err)
	}
}

// TestFuelQuantifierKeepsExactInputs 职责：检查速率和顺序变化都重新求解；使用：不同燃料或解锁配置；边界：同配置下结果才可复用。
func TestFuelQuantifierKeepsExactInputs(t *testing.T) {
	q := quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 600}}}
	f := fuelQuantifier{request: q}
	check := func(quant.Result) error { return nil }
	first := []quant.ItemRate{{ItemID: 1109, RatePerMinute: 100}, {ItemID: 1006, RatePerMinute: 200}}
	second := []quant.ItemRate{first[1], first[0]}
	third := []quant.ItemRate{first[0], first[1]}
	third[0].RatePerMinute = math.Nextafter(third[0].RatePerMinute, math.Inf(1))
	for _, needs := range [][]quant.ItemRate{first, second, third} {
		got, err := f.resolve(t.Context(), needs, check)
		if err != nil {
			t.Fatal(err)
		}
		for i, need := range needs {
			if got.Targets[i+1].ItemID != need.ItemID || got.Targets[i+1].RatePerMinute != need.RatePerMinute {
				t.Fatalf("辅助目标顺序或速率改变后错误复用：%v", got.Targets)
			}
		}
	}
	if len(f.entries) != 3 {
		t.Fatalf("应保留三个不同的辅助目标序列，实际 %d 项", len(f.entries))
	}
	locked := fuelQuantifier{request: q.WithUnlockedRecipes(func(int) bool { return false })}
	if _, err := locked.resolve(t.Context(), first, check); err == nil || len(locked.entries) != 0 {
		t.Fatalf("配方锁定的量化失败不应缓存：%v", err)
	}
}

// TestUnitFuelQuoteKeepsSettingsAndCancellation 核对同轮复用、递归换配置隔离，以及命中时仍能取消。
func TestUnitFuelQuoteKeepsSettingsAndCancellation(t *testing.T) {
	const item = 1803
	q := quant.Request{Dataset: "Vanilla", Settings: quant.Settings{MineralizeList: map[string]bool{"湮灭约束球": true, "钛合金": true}}}
	fuel := &fuelQuantifier{request: q}
	c := candidate{req: Request{Quant: q}, ctx: context.WithValue(t.Context(), unitFuelQuantifierKey{}, fuel)}
	first := c.estimateFuel(item, newEnergyEstimates())
	second := c.estimateFuel(item, newEnergyEstimates())
	if first.err != nil || len(first.plan.RawInputs) == 0 || second.err != nil ||
		len(second.plan.RawInputs) == 0 || &first.plan.RawInputs[0] != &second.plan.RawInputs[0] || len(fuel.unitQuotes) != 1 {
		t.Fatal("不同候选没有复用同一份已解算的燃料静态成本")
	}
	unshared := estimateUnitFuel(t.Context(), q, item)
	if !reflect.DeepEqual(first, unshared) {
		t.Fatalf("复用报价改变了配方、原料或功率：%+v / %+v", first, unshared)
	}
	ctx, cancel := context.WithCancel(c.ctx)
	cancel()
	c.ctx = ctx
	if hit := c.estimateFuel(item, newEnergyEstimates()); !errors.Is(hit.err, context.Canceled) || len(fuel.unitQuotes) != 1 {
		t.Fatalf("命中时忽略了取消或改写了报价：%v", hit.err)
	}
	locked := &fuelQuantifier{request: q.WithUnlockedRecipes(func(id int) bool { return id != 44 })}
	if quote := locked.unitQuote(t.Context(), item); quote.err == nil || len(locked.unitQuotes) != 0 {
		t.Fatal("递归候选复用了另一轮的配方解锁")
	}
	external := q
	external.Settings.MineralizeList = map[string]bool{"反物质燃料棒": true}
	externalFuel := &fuelQuantifier{request: external}
	if quote := externalFuel.unitQuote(t.Context(), item); quote.err != nil || quote.machines != 0 || quote.powerMW != 0 {
		t.Fatalf("外供配置继承了内制报价：%+v", quote)
	}
}
