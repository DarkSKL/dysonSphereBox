package build

// 文件职责：在球面终检之外评估密铺图的局部带节点间距，供已验收候选择优。
// 使用：按每个 Area 的局部格和相邻带中心复核；边界：近似投影不能证明游戏会合并，不替代真实世界坐标的硬拒绝。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint"
)

// denseLocalBeltKey 职责：隔离不同区域、模型和两组错位位置桶；使用：在局部平面快速查重；边界：仅比较同型号传送带。
type denseLocalBeltKey struct {
	// cell 职责：保存坐标桶与通道；使用：低 63 位为三轴，高位区分两组偏移；边界：不混入记录编号。
	cell uint64
	// model 职责：保持传送带原型身份；使用：避免跨等级比较；边界：不代替原型合法性校验。
	model int16
	// area 职责：隔离局部原点；使用：限制同区匹配；边界：跨区由世界坐标校验负责。
	area int8
}

// denseBeltMaterials 职责：从已校验的实体路线提取确定的单物料标记；使用：局部同桶时延迟构建；边界：多物料和未标明按不确定处理，不能猜测为同料。
func denseBeltMaterials(size int, lanes []TransportLane) []int {
	out := make([]int, size)
	for _, lane := range lanes {
		for _, slot := range lane.BuildingIndices {
			if slot < 0 || slot >= size {
				continue
			}
			if out[slot] == 0 {
				out[slot] = lane.ItemID
			} else if out[slot] != lane.ItemID {
				out[slot] = -1
			}
		}
	}
	return out
}

// denseFeedMaterials 职责：将已经核实的来料身份补到机器行内的独立接入段。
// 使用：局部近邻判定首次遇到同桶时。边界：只沿同区、无其他供给的单向链核实，不把图标当作单独证据，也不改写实际物流记录。
// 逻辑流：登记真实物流路线和生产用量标记 => 从有确定来料的图标向下游检查 => 仅在到达同料进料用量标记后归属中间带节。
func denseFeedMaterials(records []blueprint.Building, links *surfaceRecordLinks, summary *LogisticsSummary) []int {
	if summary == nil {
		return make([]int, len(records))
	}
	items := denseBeltMaterials(len(records), summary.Lanes)
	if len(summary.RateAnnotations) == 0 || len(summary.Lanes) == 0 {
		return items
	}
	// 独立统计全部供给，分拣器补料或带汇流均终止证据链。原生记录的预览前驱只会保留其中一条。
	incoming := make([]int, len(records))
	for i := range records {
		if next, ok := links.Lookup(records[i].OutputObjIdx); ok {
			incoming[next]++
		}
	}
	marks := map[int]int{}
	for _, m := range summary.RateAnnotations {
		if m.BuildingIndex < 0 || m.BuildingIndex >= len(records) {
			continue
		}
		mark := records[m.BuildingIndex].Parameters
		if _, ok := marks[m.BuildingIndex]; ok || m.Direction != "input" || m.ItemID <= 0 || m.DisplayedRatePerMinute <= 0 || len(mark) != 2 || int(mark[1]) != m.DisplayedRatePerMinute {
			marks[m.BuildingIndex] = -1
		} else {
			marks[m.BuildingIndex] = m.ItemID
		}
	}
	for _, p := range summary.ExternalPorts {
		marks[p.BuildingIndex] = -1
	}
	var extra []int
	for i := range records {
		b := &records[i]
		if !surfaceIsBelt(b.ItemID) || len(b.Parameters) != 2 || b.Parameters[0] <= 0 || b.Parameters[1] != 0 || b.InputObjIdx >= 0 || b.FilterID != 0 || incoming[i] != 1 || marks[i] != 0 {
			continue
		}
		item := int(b.Parameters[0])
		prev, ok := links.Lookup(links.incoming[i])
		if !ok || items[prev] != item || !surfaceIsBelt(records[prev].ItemID) || records[prev].AreaIndex != b.AreaIndex || items[i] != 0 && items[i] != item {
			continue
		}
		// 与机排图标错位共用十六节核查上限。推导身份只在全部核实后写入，不允许从一个推断结果继续外推。
		path := [17]int{i}
		for k := 1; k < len(path); k++ {
			j, ok := links.Lookup(records[path[k-1]].OutputObjIdx)
			if !ok || j == i || incoming[j] != 1 || items[j] != 0 && items[j] != item {
				break
			}
			next := &records[j]
			if !surfaceIsBelt(next.ItemID) || next.AreaIndex != b.AreaIndex || next.InputObjIdx >= 0 || next.FilterID != 0 {
				break
			}
			path[k] = j
			if len(next.Parameters) == 0 && marks[j] == 0 {
				continue
			}
			if len(next.Parameters) == 2 && int(next.Parameters[0]) == item && next.Parameters[1] > 0 && marks[j] == item {
				if extra == nil {
					extra = make([]int, len(records))
				}
				for _, idx := range path[:k+1] {
					extra[idx] = item
				}
			}
			break
		}
	}
	for i, v := range extra {
		if items[i] == 0 {
			items[i] = v
		}
	}
	return items
}

// denseLocalBeltPair 职责：找出第一对平面投影相邻且未证明同料的带；使用：给出原始编号及排序提示；边界：先按邻接平滑再分桶，和球面硬校验分开，不修改点位、连接或实际占地。
func denseLocalBeltPair(ctx context.Context, records []blueprint.Building, summary *LogisticsSummary) (int32, int32, bool, error) {
	return scanDenseLocalPairs(ctx, records, summary, nil)
}

// scanDenseLocalPairs 职责：用同一邻接与投影规则扫描异料近邻。使用：择优取第一对，错位候选一次取完所需的有限对。边界：不改变接头、物料判定或球面校验。
func scanDenseLocalPairs(ctx context.Context, records []blueprint.Building, summary *LogisticsSummary, visit func(int, int) bool) (int32, int32, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, false, err
	}
	if len(records) < 2 {
		return 0, 0, false, nil
	}
	// 仅用于估计图纸自身的几何余量，采用半径 200 的基面标称格距，不读取落地纬度。
	const grid = 2 * math.Pi / 5
	var local surfaceEncoding
	links := local.recordLinks(records)
	if links.belts < 2 {
		return 0, 0, false, nil
	}
	points := make([]vector, len(records))
	for i := range records {
		p := records[i].LocalOffset
		points[i] = vector{x: float64(p.X) * grid, y: float64(p.Y) * grid, z: float64(p.Z) * 4 / 3}
	}
	var items []int
	seen := make(map[denseLocalBeltKey]int, 2*links.belts)
	done := ctx.Done()
	for i := range records {
		if generationCancelled(done) {
			return 0, 0, false, ctx.Err()
		}
		r := &records[i]
		if !surfaceIsBelt(r.ItemID) {
			continue
		}
		point := denseBeltMergePoint(i, records, points, links)
		for pass, cell := range denseBeltPositionKeys(point) {
			key := denseLocalBeltKey{cell: cell | uint64(pass)<<63, model: r.ModelIndex, area: r.AreaIndex}
			first, found := seen[key]
			seen[key] = i
			if !found {
				continue
			}
			if items == nil {
				items = denseFeedMaterials(records, links, summary)
			}
			if items[i] > 0 && items[i] == items[first] {
				continue
			}
			if visit == nil || !visit(first, i) {
				return records[first].Index, r.Index, true, nil
			}
		}
	}
	// 多路汇流时，上游记录的顺序可能影响邻接平滑。主检查采用装配顺序的末路，
	// 再对首路不同的少数汇流口做一次局部检查。只使用临时索引，不写入球面校验的链接。
	first := links.incoming
	for i := len(records) - 1; i >= 0; i-- {
		if i&255 == 0 && generationCancelled(done) {
			return 0, 0, false, ctx.Err()
		}
		r := &records[i]
		if !surfaceIsBelt(r.ItemID) {
			continue
		}
		j, ok := links.Lookup(r.OutputObjIdx)
		if !ok || !surfaceIsBelt(records[j].ItemID) || first[j] == r.Index {
			continue
		}
		// 按倒序更新前驱。中间及首路的投影也须与已登记的其他带段保持间距。
		first[j] = r.Index
		point := denseBeltMergePoint(j, records, points, links)
		for pass, cell := range denseBeltPositionKeys(point) {
			key := denseLocalBeltKey{cell: cell | uint64(pass)<<63, model: records[j].ModelIndex, area: records[j].AreaIndex}
			other, found := seen[key]
			seen[key] = j
			if !found || other == j {
				continue
			}
			if items == nil {
				items = denseFeedMaterials(records, links, summary)
			}
			if items[j] > 0 && items[j] == items[other] {
				continue
			}
			if visit == nil || !visit(other, j) {
				return records[other].Index, records[j].Index, true, nil
			}
		}
	}
	return 0, 0, false, nil
}

// candidateEnvelopeCost 职责：在同形状验收档和同设施数下折算走线和余量代价；使用：面积与线网代价先按几何平均折算，另按边长折算拥堵、入口和联产压力；边界：入口至多一格，密铺贴带代价按图纸规模取一到三格，不改真实面积和硬规则。
func candidateEnvelopeCost(m LayoutMetrics) float64 {
	extra := m.inputMarginCost + m.coProductMargin
	if m.localBeltRisk {
		extra += min(3., max(1., math.Sqrt(m.EnvelopeArea)*.08))
	}
	return m.EnvelopeArea + conveyorAreaCost(m) + extra*(2*math.Sqrt(m.EnvelopeArea)+extra)
}
