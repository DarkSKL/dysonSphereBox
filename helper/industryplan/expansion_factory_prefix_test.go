package industryplan

import (
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestRetainedFactoryMoveTraceUsesMovedBlock 验证改派前缀时不误报末尾触发失败的制造块。
func TestRetainedFactoryMoveTraceUsesMovedBlock(t *testing.T) {
	previous := Result{Planets: []PlanetPlan{{
		PlanetID: 1502, BlockIDs: []string{"搬走的前缀", "原失败块"},
		Plan: quant.Result{Productions: []quant.Production{
			{MainItemID: 1143, MachineCount: 32},
			{MainItemID: 1127, MachineCount: 16},
		}},
	}}}
	move := retainedFactoryMoveTrace(previous, 1502, 5706, "搬走的前缀")
	if move == nil || move.Kind != "factory-move-trial" || move.ToPlanetID != 5706 || move.ItemID != 1143 || move.MachineCount != 32 {
		t.Fatalf("试排记录未使用实际迁移的制造块：%+v", move)
	}
	if unknown := retainedFactoryMoveTrace(previous, 1502, 5706, "未知块"); unknown != nil {
		t.Fatalf("找不到制造块时不能猜测改派详情：%+v", unknown)
	}
}

// TestRetainedPrefixMoveRequiresRepeatedContract 只在同一改过的工地重复退件后试搬一块，原候选不应被写入。
func TestRetainedPrefixMoveRequiresRepeatedContract(t *testing.T) {
	feed := quant.ItemRate{ItemID: 1142, RatePerMinute: 30}
	spray := quant.ItemRate{ItemID: 1143, RatePerMinute: 20}
	row := quant.Production{RecipeID: 108, MachineID: 2303, MachineCount: 16, Inputs: []quant.ItemRate{feed}, Outputs: []quant.ItemRate{spray}, Capacity: &quant.ProductionCapacity{PowerMW: 12}}
	site := func(id int64, ids ...string) PlanetPlan {
		rows := make([]quant.Production, len(ids))
		for i := range rows {
			rows[i] = row
		}
		return PlanetPlan{PlanetID: id, BlockIDs: ids, Plan: quant.Result{Productions: rows}}
	}
	a, b, c := site(10, "unchanged", "removed", "failure"), site(20, "works"), site(30, "other")
	b.Ports = []Port{{ItemID: 1142, Kind: "mining", RatePerMinute: 60}}
	c.Ports = b.Ports
	prior := Result{Verified: true, Planets: []PlanetPlan{a, b, c}, Actuals: map[int64]PlanetActual{10: {}, 20: {}, 30: {}}}
	power := &PowerPlan{PowerMW: 100, RequiredMW: 80}
	planets := map[int64]Planet{10: {ID: 10, Buildable: true}, 20: {ID: 20, Buildable: true}, 30: {ID: 30, Buildable: true}}
	for _, name := range []string{"new-prefix", "removed-prefix", "no-prefix-change", "changed-physical-input", "receiver-no-proof", "receiver-no-power", "receiver-wrong-recipe"} {
		t.Run(name, func(t *testing.T) {
			state := retainedPrefixRepair{}
			from := site(10, "unchanged", "failure")
			if name == "new-prefix" {
				from = site(10, "unchanged", "new", "failure")
			}
			if name == "no-prefix-change" {
				from = a
			}
			from.Power = &PowerPlan{Count: 41}
			trial := Result{Planets: []PlanetPlan{from, b, c}, Actuals: map[int64]PlanetActual{20: {Power: power}}}
			if name == "receiver-no-proof" {
				delete(trial.Actuals, 20)
			}
			if name == "receiver-no-power" {
				trial.Actuals[20] = PlanetActual{Power: &PowerPlan{PowerMW: 100, RequiredMW: 90}}
			}
			if name == "receiver-wrong-recipe" {
				different := site(20, "works")
				different.Plan.Productions[0].RecipeID = 107
				different.Ports = b.Ports
				trial.Planets[1] = different
			}
			issue := &FactoryPlacementError{FirstUnplaced: len(from.BlockIDs) - 1, Err: errors.New("module 104: GEN_E_SHAPE")}
			policy := assignment{retainedWorksites: true, moves: map[string]int64{"failure": 10}}
			if _, _, ok := state.offer(policy, trial, prior, 10, issue, planets); ok {
				t.Fatal("single failure moved work")
			}
			if name == "changed-physical-input" {
				trial.Planets[0].Power = &PowerPlan{Count: 42}
			}
			issue.Err = errors.New("module 103: GEN_E_SHAPE")
			got, block, ok := state.offer(policy, trial, prior, 10, issue, planets)
			if name != "new-prefix" && name != "removed-prefix" {
				if ok {
					t.Fatal("unproven recipient or physical repetition passed")
				}
				return
			}
			want := "failure"
			if name == "new-prefix" {
				want = "new"
			}
			if !ok || block != want || got.moves[want] != 20 || got.moves["unchanged"] != 10 || got.moves["other"] != 30 ||
				got.verifyFirst != 10 || policy.moves["failure"] != 10 {
				t.Fatalf("wrong singleton move: %s %v %v", block, got.moves, ok)
			}
			if _, _, ok := state.offer(policy, trial, prior, 10, issue, planets); ok {
				t.Fatal("already tried same site")
			}
		})
	}
}
