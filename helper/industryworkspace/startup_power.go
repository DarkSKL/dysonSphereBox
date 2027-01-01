package industryworkspace

// 文件职责：逐座核验原版施工图充电参数，给出本星同时预充条件或分批顺序。使用：拆图冻结及两种施工清单。
// 边界：以已核验的电源和实际网络供电为条件，不新增电网或假设机队已装入。

import (
	"fmt"
	"math"
	"strings"

	"DysonSphereBox/helper/industryplan"
)

// stationStartup 职责：保留已通过复验的实物清单。使用：按充电凭证顺序接电。边界：配船阶段只更新货槽，不再改充电。
type stationStartup struct {
	towers         []*freightTower
	planetary      []int64 // 分图读回的各行星站焦耳数，预充首批接入、全程保留供电。
	precise, below int     // 滑块无法精确还原的塔数，其中低于滑块下限的塔数。
	reserve        float64 // 非塔待机和燃料供料预留，单位 MW。
	peak, minimum  int64   // 星际塔上限合计与按船机功率及最大单次扣电反推的最小合计，单位 J/tick。
}

// verifyStationStartup 职责：用分图经纬度一一对应整星充电参数。使用：整星发布前。边界：不能用全星总数掩盖单塔不足。
func verifyStationStartup(id int64, towers []*freightTower, rows []industryplan.StationCharge) (stationStartup, error) {
	// 分图重排可能改变原顺序。沿用供电分配时的高负荷优先次序，不动航线表的塔序。
	start := stationStartup{towers: make([]*freightTower, 0, len(rows))}
	if len(rows) != len(towers) {
		return stationStartup{}, fmt.Errorf("星球 %d 星际塔充电凭证数量与分图不符", id)
	}
	manifest := freightManifest{towers: map[int64][]*freightTower{id: towers}}
	seen := make(map[*freightTower]bool, len(rows))
	for _, r := range rows {
		t, err := manifest.locate(id, r.Longitude, r.Latitude)
		if err != nil {
			return stationStartup{}, err
		}
		minimum, err := r.MinimumJoules()
		if err != nil {
			return stationStartup{}, err
		}
		if seen[t] || t.charge != r.Joules || t.charge < minimum || t.charge > 5000000 {
			return stationStartup{}, fmt.Errorf("星球 %d 第 %d 张图塔 #%d 充电凭证重复或功率不符，实装 %d、合同 %d、最低 %d 焦耳/帧", id, t.sheet, t.index, t.charge, r.Joules, minimum)
		}
		seen[t] = true
		start.towers = append(start.towers, t)
		start.minimum += int64(minimum)
		start.peak += int64(t.charge)
		if t.charge < 500000 {
			start.below++
		}
		if t.charge < 500000 || t.charge%50000 != 0 {
			start.precise++
		}
	}
	return start, nil
}

// write 职责：列明逐星充电余量及精确设定。使用：停产预充。边界：分批只在实接其他负荷不超过预留且各批可隔离时成立。
func (s stationStartup) write(out *strings.Builder, capacity, peak float64) prechargeBudget {
	if len(s.towers) == 0 && len(s.planetary) == 0 {
		return prechargeBudget{}
	}
	fmt.Fprintf(out, "  已核对 %d 座星际塔，逐塔最低充电上限合计 %.5f MW，实设合计 %.5f MW。为其他设备待机和供料预留 %.5f MW。\n", len(s.towers), float64(s.minimum)*.00006, float64(s.peak)*.00006, s.reserve)
	if s.precise > 0 {
		fmt.Fprintf(out, "  其中 %d 座采用蓝图精确值，%d 座低于滑块下限。保持原图设置，勿动充电滑块。\n", s.precise, s.below)
	}
	if capacity >= peak+s.reserve {
		fmt.Fprintf(out, "  电源达到计划出力且其他负荷不超过 %.5f MW 时，可同时预充。先让塔蓄电，再装船机。\n", math.Floor((capacity-peak)*100000)/100000)
		return s.precharge(out, peak, []int{len(s.towers)})
	}
	// 行星站全额预留。各批起动时，已充满的星际塔每座仍取 0.06 MW。
	planetary := max(int64(0), int64(math.Round(peak/.00006))-s.peak)
	room := int64(math.Floor((capacity-s.reserve)/.00006)) - planetary
	if room < 0 {
		out.WriteString("  需分批接入。行星站同时接电已超出预算，先隔离负荷并核实可用供电，再按现场分批预充和备料。\n")
		return prechargeBudget{}
	}
	if len(s.planetary) > 0 {
		out.WriteString("  行星站随首批一起接入，后续各批保持连接。\n")
	}
	var ends []int
	out.WriteString("  预留待机和供料后需分批接入，按图号和图内塔号隔离各批。上一批充满后再接下一批，预充期间不要派船机。\n")
	for first := 0; first < len(s.towers); {
		last := first
		used := int64(first) * 1000
		for last < len(s.towers) && used+int64(s.towers[last].charge) <= room {
			used += int64(s.towers[last].charge)
			last++
		}
		if last == first {
			gap := used + int64(s.towers[first].charge) - room
			fmt.Fprintf(out, "  图 %d 塔 #%d 起，剩余功率不足以按图接入单塔，按每帧整数焦耳预算尚缺 %.5f MW。先隔离其他负荷并核实可用供电，再逐塔预充。\n", s.towers[first].sheet, s.towers[first].index, float64(gap)*.00006)
			return prechargeBudget{}
		}
		fmt.Fprintf(out, "  同批接入 %d 座，含前批待机 %.5f MW", last-first, float64(used)*.00006)
		for _, t := range s.towers[first:last] {
			fmt.Fprintf(out, "  图%d#%d", t.sheet, t.index)
		}
		out.WriteByte('\n')
		ends = append(ends, last)
		first = last
	}
	return s.precharge(out, peak, ends)
}
