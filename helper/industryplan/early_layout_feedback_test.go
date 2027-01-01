package industryplan

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"DysonSphereBox/helper/quant"
)

// TestEarlyContractFeedback 用三个受控工位核对真失败、已完成实物和已取消后序的区分。
func TestEarlyContractFeedback(t *testing.T) {
	start := make(chan struct{})
	accepted := make(chan struct{})
	var finished atomic.Int32
	reason := &PowerLoadError{RequiredMW: 120, Err: errors.New("需补电")}
	jobs := []siteLayoutCheck{{input: PlanetPlan{PlanetID: 1}}, {input: PlanetPlan{PlanetID: 2}}, {input: PlanetPlan{PlanetID: 3}}, {input: PlanetPlan{PlanetID: 4}}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	validator := func(c context.Context, p PlanetPlan) (PlanetActual, error) {
		defer finished.Add(1)
		switch p.PlanetID {
		case 1:
			<-start
			return PlanetActual{Artifact: 1}, nil
		case 2:
			<-accepted
			return PlanetActual{}, reason
		case 3:
			close(start)
			<-c.Done()
			return PlanetActual{}, errors.New("已取消的工位")
		default:
			<-c.Done()
			return PlanetActual{}, context.Canceled
		}
	}
	done := false
	records, early, pending := checkEarlyLayoutBatch(ctx, jobs, 3, validator, Progress{}, func(p Progress) {
		if p.Completed == 1 && !done {
			done = true
			close(accepted)
		}
	})
	id, err := layoutBatchFailure(records)
	if !early || ctx.Err() != nil || len(records) != 2 || len(pending) != 0 || id != 2 || !errors.Is(err, reason) || records[0].actual.Artifact != 1 || finished.Load() < 3 {
		t.Fatalf("错误提前回执 %+v, %v, %d, %v", records, early, id, err)
	}
	records, early, pending = checkEarlyLayoutBatch(ctx, jobs, 3, func(ctx context.Context, p PlanetPlan) (PlanetActual, error) {
		return PlanetActual{Artifact: p.PlanetID}, nil
	}, Progress{}, func(Progress) {})
	if early || len(records) != 4 || len(pending) != 0 {
		t.Fatalf("全成功工地没有收齐：%d", len(records))
	}
	a := assignment{}
	b := a
	b.completeFeedback = true
	if a.searchFingerprint(Result{}) == b.searchFingerprint(Result{}) {
		t.Fatal("完整后备被快查去重")
	}
}

// TestEarlyMeasuredPowerEvidence 职责：按确定顺序复核取消边界；使用：首退实测欠电时联合报价。
// 边界：仅未通过工位在被取消前登记的荷重参与，既不是终检退件，也不延迟停止。
func TestEarlyMeasuredPowerEvidence(t *testing.T) {
	for _, firstMeasured := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		pendingReady, cheaperPassed := make(chan struct{}), make(chan struct{})
		var jobs []siteLayoutCheck
		for id := int64(1); id <= 4; id++ {
			jobs = append(jobs, siteLayoutCheck{input: PlanetPlan{PlanetID: id, Power: &PowerPlan{RequiredMW: 90, PowerMW: 100}}})
		}
		primary := &PowerLoadError{RequiredMW: 106, MeasuredLayout: firstMeasured, Err: errors.New("首星退件")}
		higher := &PowerLoadError{RequiredMW: 115, MeasuredLayout: true, Err: errors.New("在途同合同实测高负荷")}
		lower := &PowerLoadError{RequiredMW: 103, MeasuredLayout: true, Err: errors.New("在途同合同实测较低负荷")}
		checked, early, pending := checkEarlyLayoutBatch(ctx, jobs, 4, func(job context.Context, site PlanetPlan) (PlanetActual, error) {
			switch site.PlanetID {
			case 1:
				for _, ready := range []chan struct{}{pendingReady, cheaperPassed} {
					select {
					case <-ready:
					case <-job.Done():
						return PlanetActual{}, job.Err()
					}
				}
				return PlanetActual{}, primary
			case 2:
				ObserveEarlyLayoutPower(job, higher)
				ObserveEarlyLayoutPower(job, lower)
				close(pendingReady)
				<-job.Done()
				return PlanetActual{}, job.Err()
			case 3:
				ObserveEarlyLayoutPower(job, lower)
				return PlanetActual{Power: site.Power}, nil
			default:
				<-job.Done()
				ObserveEarlyLayoutPower(job, lower)
				return PlanetActual{}, errors.New("取消后的伪错误")
			}
		}, Progress{}, func(p Progress) {
			if p.PlanetID == 3 && p.Completed == 1 && p.Trace != nil && p.Trace.Kind == "site-checked" {
				close(cheaperPassed)
			}
		})
		id, err := layoutBatchFailure(checked)
		if ctx.Err() != nil || !early || len(checked) != 2 || id != 1 || !errors.Is(err, primary) || checked[1].input.PlanetID != 3 {
			cancel()
			t.Fatalf("主退件及已验实物必须保持原状: %v %d %v", early, id, checked)
		}
		cancel()
		if firstMeasured && (len(pending) != 1 || pending[0].planetID != 2 || pending[0].err != lower) || !firstMeasured && len(pending) != 0 {
			t.Fatalf("本轮只带回取消前有实物且尚未终验通过的最轻报价: %v", pending)
		}
	}
}

// TestEarlyPowerQuoteRequiresSameWorksites 职责：验证联合补电候选拒绝迁厂、换台数和未增供；使用：燃料闭合后。
// 边界：独立的原单星报价不接受附带实测修正。
func TestEarlyPowerQuoteRequiresSameWorksites(t *testing.T) {
	const primary, other, fuelSite = 17, 23, 41
	oldPower := &PowerPlan{RequiredMW: 95, PowerMW: 100}
	book := Result{Planets: []PlanetPlan{
		{PlanetID: primary, BlockIDs: []string{"原星工序"}, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 3}}}, Power: oldPower},
		{PlanetID: other, BlockIDs: []string{"另一工序"}, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 2}}}, Power: oldPower},
		{PlanetID: fuelSite, BlockIDs: []string{"其它工地制燃料"}, Plan: quant.Result{Productions: []quant.Production{{MachineCount: 2}}}, Power: oldPower},
	}}
	base := assignment{moves: map[string]int64{"原星工序": primary, "另一工序": other, "其它工地制燃料": fuelSite}, powerMultipliers: map[int64]float64{primary: 1.12}}
	hint := &PowerLoadError{RequiredMW: 107, MeasuredLayout: true, Err: errors.New("实物已接电但容量不足")}
	feedback := &earlySiteFeedback{cause: hint, pendingPower: []siteFailure{{other, hint}}}
	paired, applied := earlyPowerQuote(base, book, feedback)
	if len(applied) != 1 || paired.powerMultipliers[other] <= 1 || base.powerMultipliers[other] != 0 || paired.powerMultipliers[primary] != 1.12 {
		t.Fatalf("附带报价不得替换原单星修复: %+v %v", paired, applied)
	}
	changed := book
	changed.Planets = append([]PlanetPlan(nil), book.Planets...)
	changed.Planets[1].Power = &PowerPlan{RequiredMW: 107, PowerMW: 110}
	changed.Planets[2].Plan.Productions = []quant.Production{{MachineCount: 3}}
	if !supportsEarlyPowerQuote(book, changed, applied) || supportsEarlyPowerQuote(book, book, applied) {
		t.Fatal("其它工地原地增补燃料且新机组补足实测用电时才优先")
	}
	changed.Planets[1].Plan.Productions = []quant.Production{{MachineCount: 1}}
	if supportsEarlyPowerQuote(book, changed, applied) {
		t.Fatal("燃料重算减少制造台数后不应沿用旧负荷提示")
	}
	changed.Planets[1].BlockIDs = []string{"迁入新块"}
	changed.Planets[1].Plan.Productions = book.Planets[1].Plan.Productions
	if supportsEarlyPowerQuote(book, changed, applied) {
		t.Fatal("同台数但不同工区不应沿用旧负荷提示")
	}
	changed.Planets[1].BlockIDs = book.Planets[1].BlockIDs
	changed.Planets[2].PlanetID++
	if supportsEarlyPowerQuote(book, changed, applied) {
		t.Fatal("即使实测星未变，同时迁厂的候选也不应沿用旧负荷提示")
	}
}

// TestEarlyReceiptBindsToNamedPlanet 核对取消前序后，后序星的实物不会被指派给数组开头的其他星。
func TestEarlyReceiptBindsToNamedPlanet(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	sites := []PlanetPlan{{PlanetID: 1}, {PlanetID: 2}, {PlanetID: 3}, {PlanetID: 4}}
	r := Result{Planets: sites}
	r.Plan.MachineCount = 2500
	second := make(chan struct{})
	var once atomic.Bool
	bad := &PowerLoadError{RequiredMW: 120, Err: errors.New("欠电")}
	v := func(ctx context.Context, p PlanetPlan) (PlanetActual, error) {
		switch p.PlanetID {
		case 1, 4:
			<-ctx.Done()
			return PlanetActual{}, ctx.Err()
		case 2:
			return PlanetActual{Artifact: 2}, nil
		case 3:
			<-second
			return PlanetActual{}, bad
		}
		panic("未知工地")
	}
	id, err := verifyCandidate(ctx, &r, Result{}, assignment{}, World{LayoutWorkers: 3}, v, func(p Progress) {
		if p.Completed == 1 && once.CompareAndSwap(false, true) {
			close(second)
		}
	})
	if id != 3 || !errors.Is(err, bad) || r.Actuals[2].Artifact != 2 || len(r.Actuals) != 1 {
		t.Fatalf("跨星回执绑定错误：%d, %v, %+v", id, err, r.Actuals)
	}
}
