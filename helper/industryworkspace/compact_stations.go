package industryworkspace

// 文件职责：以同一订单已经省出的实物塔支持局部短航分塔。使用：同批独立工地均复核完毕后。
// 边界：仅分配建筑数量，不合并不同星球的电力、机位、矿路、运力、库存和交付能力。

import (
	"cmp"
	"fmt"
	"slices"

	"DysonSphereBox/helper/industryplan"
)

// compactStationChoice 描述一颗星的已验收变更。extra 正数需要本批其它星节约的塔，负数实际省塔。
type compactStationChoice struct {
	planet       int64
	extra, saved int
	actual       *industryplan.PlanetActual
}

// stationChoices 优先保留整单建筑节约量最高的组合。同收益时尽量少占塔，剩余平手按每塔收益和星球编号排定。
// 候选不可拆分，不能为凑塔数只使用一部分工区。原图退件和无节省的工地不提供额度。
func stationChoices(rows []compactStationChoice) []compactStationChoice {
	free := 0
	var pending []compactStationChoice
	for _, row := range rows {
		if row.actual == nil || row.saved <= 0 {
			continue
		}
		if row.extra > 0 {
			pending = append(pending, row)
		} else {
			free -= row.extra
		}
	}
	slices.SortFunc(pending, func(a, b compactStationChoice) int {
		if n := cmp.Compare(int64(b.saved)*int64(a.extra), int64(a.saved)*int64(b.extra)); n != 0 {
			return n
		}
		return cmp.Compare(a.planet, b.planet)
	})
	// 一座星只能整份采用。预算紧张时，按每座塔的平均节约量排序可能浪费余量。
	// 先剔除单项已超额者，能全部采用的常见情况不分配动态规划表。
	need := 0
	pending = slices.DeleteFunc(pending, func(row compactStationChoice) bool {
		if row.extra > free {
			return true
		}
		need += row.extra
		return false
	})
	if need <= free {
		return pending
	}
	// best[k] 为最多增设 k 座塔的最优完整组合。倒序更新避免同星重复使用。
	// 相同节约量先选塔数更少者，仍相同时保留排序在前的候选。
	type score struct{ saved, towers int }
	best := make([]score, free+1)
	chosen := make([][]bool, len(pending))
	for i, row := range pending {
		chosen[i] = make([]bool, free+1)
		for budget := free; budget >= row.extra; budget-- {
			candidate := best[budget-row.extra]
			candidate.saved += row.saved
			candidate.towers += row.extra
			cur := best[budget]
			if candidate.saved > cur.saved || candidate.saved == cur.saved && candidate.towers < cur.towers {
				best[budget], chosen[i][budget] = candidate, true
			}
		}
	}
	var accepted []compactStationChoice
	for i := len(pending) - 1; i >= 0; i-- {
		if chosen[i][free] {
			accepted = append(accepted, pending[i])
			free -= pending[i].extra
		}
	}
	slices.Reverse(accepted)
	return accepted
}

// applyStationChoices 在主调度器中一次性写回分塔选择。后续派船、货槽、补能和原图回退与其它紧凑图一致。
func applyStationChoices(plan *industryplan.Result, rows []compactStationChoice, progress func(industryplan.Progress)) {
	accepted := stationChoices(rows)
	for _, row := range accepted {
		plan.Actuals[row.planet] = *row.actual
		if progress != nil {
			msg := fmt.Sprintf("按原合同压缩制造工区，增加 %d 座分流塔，实物合计少 %d 个建筑，本单塔数未增加", row.extra, row.saved)
			progress(industryplan.Progress{Phase: "blueprint", PlanetID: row.planet, Trace: &industryplan.ProgressTrace{Kind: "compact-accepted", Reason: msg}})
		}
	}
	if len(accepted) > 0 {
		plan.ReconcileExpandedFleet()
	}
}
