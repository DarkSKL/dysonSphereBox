package industryworkspace

// 文件职责：把复核过的站组写进施工分图，并为其余航线列出一次性操作。
// 使用：最终分工的逐塔分流通过后。边界：站组只决定相容的塔对，不承诺按比例派遣。

import (
	"context"
	"encoding/csv"
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"
)

// setStationGroups 先核定每个供需槽的派船优先级，再把组位写回最终分图。原有的整星回执仍可用于其他订单。
func (b *Bundle) setStationGroups(ctx context.Context, free uint64) error {
	m := b.freight
	assigned, err := m.proposeStationGroups(ctx, free)
	if err != nil {
		return err
	}
	if err = m.checkStationGroups(ctx, free, assigned); err != nil {
		return err
	}
	assigned = b.optimizeStationRoutes(ctx, free, assigned)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err = b.encodeStationGroups(ctx, assigned); err != nil {
		return err
	}
	m.groups = assigned
	pairs := m.stationPairs()
	total, manual := len(pairs), 0
	for _, link := range pairs {
		if m.sharedGroup(link) == 0 {
			manual++
		}
	}
	if total > 0 {
		b.Report.Warnings = append(b.Report.Warnings, fmt.Sprintf("共 %d 对物流塔。蓝图站组已匹配 %d 对，粘贴后需手动建立 %d 对。请先核对站组占用和旧航线。", total, total-manual, manual))
	}
	return nil
}

// sharedGroup 以实际写入的两端交集确定模式。整单共组时仍读取原有塔参数。
func (m *freightManifest) sharedGroup(p towerLink) uint64 {
	return (p[0].group | m.groups[p[0]]) & (p[1].group | m.groups[p[1]])
}

// stationPairs 合并双向与多货站对，手工部分在前，依图序与塔号排列。
func (m *freightManifest) stationPairs() []towerLink {
	seen := make(map[towerLink]bool)
	var pairs []towerLink
	for _, r := range m.rows {
		p := freightLink(r.from.tower, r.to.tower)
		if !seen[p] {
			seen[p] = true
			pairs = append(pairs, p)
		}
	}
	slices.SortFunc(pairs, func(a, b towerLink) int {
		if x, y := m.sharedGroup(a) != 0, m.sharedGroup(b) != 0; x != y {
			if x {
				return 1
			}
			return -1
		}
		for i := range a {
			x, y := a[i], b[i]
			if x.id != y.id {
				if x.id < y.id {
					return -1
				}
				return 1
			}
			if x.sheet != y.sheet {
				return x.sheet - y.sheet
			}
			if x.index != y.index {
				return int(x.index) - int(y.index)
			}
		}
		return 0
	})
	return pairs
}

// stationGroupsText 使用从 1 开始的界面编号，保留高低字之间空出的符号位。
func stationGroupsText(mask uint64) string {
	var ids []string
	for ; mask != 0; mask &= mask - 1 {
		ids = append(ids, fmt.Sprintf("组%d", bits.TrailingZeros64(mask)+1))
	}
	return strings.Join(ids, "、")
}

// writeStationPairs 把建立一次即可的站对与需要核查的全部货物分列成表。两端按星号排列，不用表格次序推断货向。
func (m *freightManifest) writeStationPairs(out *strings.Builder) {
	pairs := m.stationPairs()
	if len(pairs) == 0 {
		return
	}
	manual := 0
	for _, p := range pairs {
		if m.sharedGroup(p) == 0 {
			manual++
		}
	}
	fmt.Fprintf(out, "共 %d 对塔，蓝图已用站组匹配 %d 对，需手动建立 %d 对。先处理旧航线，再按站对清单从上到下核对。\n", len(pairs), len(pairs)-manual, manual)
	if manual < len(pairs) {
		out.WriteString("标有「蓝图站组」的塔对无需再建航线。按原图保留全部站组和指定航线设置，勿把旧塔或其他工包加入相同站组。存档已变化或组位被占用时，请按新存档重新生成。\n")
	}
	if manual > 0 {
		out.WriteString("只给「手动建立」的塔对添加站对站航线，每对建一次。需要分批开启时，仅分批建立清单中的手动站对。同一塔的其他货槽可能使用站组，保留原图组位。不要另建天体航线。\n")
	}
	out.WriteString("甲乙按星球编号排列，货向以逐塔航线表为准。只给表中发货塔按指定数量装船，多行共用同一塔的船数。纯收货塔不装船，保持自动补船关闭。\n\n【站对清单.csv】\n")
	w := csv.NewWriter(out)
	_ = w.Write([]string{"操作", "甲星", "甲图序", "甲塔索引", "甲经度", "甲纬度", "甲站组", "乙星", "乙图序", "乙塔索引", "乙经度", "乙纬度", "乙站组", "共享站组"})
	for _, p := range pairs {
		shared := m.sharedGroup(p)
		action := "手动建立"
		if shared != 0 {
			action = "蓝图站组"
		}
		row := []string{action}
		for _, t := range p {
			row = append(row, strconv.FormatInt(t.id, 10), strconv.Itoa(t.sheet), strconv.Itoa(int(t.index)),
				strconv.FormatFloat(t.lon, 'f', 5, 64), strconv.FormatFloat(t.lat, 'f', 5, 64), stationGroupsText(t.group|m.groups[t]))
		}
		_ = w.Write(append(row, stationGroupsText(shared)))
	}
	w.Flush()
	out.WriteString("【站对清单.csv 结束】\n")
}
