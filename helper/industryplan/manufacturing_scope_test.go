package industryplan

import (
	"context"
	"errors"
	"slices"
	"testing"

	"DysonSphereBox/helper/quant"
)

func TestMeasuredPowerOnlyForOneManufacturingSite(t *testing.T) {
	for _, test := range []struct {
		name   string
		rows   [][]int
		wantBC bool
	}{
		{"无制造", [][]int{nil, nil}, false},
		{"零台仅占行", [][]int{{0}, nil}, false},
		{"单星单工地", [][]int{{2}}, false},
		{"一颗制造星和服务星", [][]int{{2}, nil}, true},
		{"同星多行只算一处", [][]int{nil, {2, 3, 4}, nil}, true},
		{"同星多行和零台服务星", [][]int{{2, 3}, {0}}, true},
		{"两颗直接制造星", [][]int{{2}, {1}}, false},
		{"三颗星中两颗制造", [][]int{{2}, nil, {3, 4}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := Result{Planets: make([]PlanetPlan, len(test.rows))}
			for i, rows := range test.rows {
				item.Planets[i].PlanetID = int64(i + 1)
				for _, units := range rows {
					item.Planets[i].Plan.Productions = append(item.Planets[i].Plan.Productions, quant.Production{MachineCount: units})
				}
			}
			current := evaluated{result: item}
			replacement := current
			replacement.result.Planets = slices.Clone(item.Planets)
			replacement.result.Planets[0].Power = &PowerPlan{Count: 2}
			power := &PowerLoadError{RequiredMW: 100, MeasuredLayout: true, Err: errors.New("实装不足")}
			factory := &FactoryPlacementError{FirstUnplaced: 1, DeferredTemplates: true, Err: errors.New("本星制造尾部待修")}
			calls := 0
			verify := func(ctx context.Context, result *Result, _ assignment) (int64, error) {
				calls++
				if calls == 1 {
					if !canDeferFactoryDuringReview(ctx) {
						t.Fatal("入口已禁止 BB")
					}
					if failure := DeferFastLayoutPower(ctx, power); failure != nil {
						return 1, failure
					}
					// 原 Generate 在本次调用内恢复原合同，随后逐星把可迁尾部反馈交给规划器。
					return 1, factory
				}
				if canDeferFactoryDuringReview(ctx) || DeferFastLayoutPower(ctx, power) != nil {
					t.Fatal("BC 第二阶段必须完整核验")
				}
				if result.Planets[0].Power != nil {
					return 1, errors.New("替代合同严格核验失败")
				}
				return 0, nil
			}
			adjustments := 0
			adjust := func(id int64, _ Result, cause error) (evaluated, bool) {
				adjustments++
				if id != 1 || !errors.Is(cause, power) {
					t.Fatal("补电反馈星或原始实装测值错误")
				}
				return replacement, true
			}
			_, result, _, err := verifyMeasuredPowerFirst(t.Context(), current, item, verify, adjust)
			if test.wantBC {
				if calls != 3 || adjustments != 1 || err != nil || result.Planets[0].Power != nil {
					t.Fatalf("应先核补电，失败后完整恢复原合同，核验 %d，补电 %d，错误 %v", calls, adjustments, err)
				}
			} else if calls != 1 || adjustments != 0 || !errors.Is(err, factory) {
				t.Fatalf("应由原整星回退交回 BB 反馈，核验 %d，补电 %d，错误 %v", calls, adjustments, err)
			}
		})
	}
}
