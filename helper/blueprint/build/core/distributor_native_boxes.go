package build

// 文件职责：估算多工序配送原料箱在纬向上的展开长度，为密集箱面选用原生短排并预检完整动态盒。
// 使用：已许可的大厂赤道窗口。边界：只新增首项，保留原地面机排、回退组和全部施工校验，不以展开长度判定能否建设。

import (
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
	"DysonSphereBox/utils/exact"
	"slices"
)

// distributorBoxGroup 职责：区分逐箱精确落位与原地面大厂首项。使用：候选和回退依赖。边界：不能更改请求密度。
const distributorBoxGroup = "large-distributor-native-boxes"

// distributorShortBoxGroup 职责：为限坡原生大厂保留独立的短带回退。
// 使用：上游原生方案受阻后按短接头重组供需。边界：不改变首选资格和原地面候选。
const distributorShortBoxGroup = "large-distributor-short-boxes"

// nativeBoxAssembly 职责：识别需完整检验箱面和臂位的原生组。使用：装配和候选校验。边界：地面回退仍按原配置。
func (s DistributorCandidateSpec) nativeBoxAssembly() bool {
	return s.GroupID == distributorBoxGroup || s.GroupID == distributorShortBoxGroup
}

// distributorBoxKey 职责：标记需要在经纬落位时同时检查全部分拣器实物的候选。
// 使用：装配任务本地。边界：保持原带节点检测精度，未闭合的单元仍接受原有粗筛与最终碰撞检查。
type distributorBoxKey struct{}

// preferNativeDistributorBoxes 职责：在重复工序较多且供料箱的展开长度达到首个纬向窗口时优先原生机排。
// 使用：仅给密铺多工序大厂选择试装次序。边界：箱子可交错和折叠，估计值不作容量或占地证明。
// 逻辑流：取带与三条单格臂的较小吞吐量 => 每种原料独立向上取整箱面和箱数 => 逐箱估算三格本体和每个出料面的带端。
// 限坡时各路出箱需要连续的坡道空间，累计计算各料。允许垂直接线时不同原料可独立绕行，只按最长的一组排序。
func (input *PreparedInput) preferNativeDistributorBoxes() bool {
	req := input.request
	if req.Mode != 2 || req.Density != densityDense || req.search == nil || req.search.LargeLayoutThreshold < 1 ||
		len(req.productions) < 2 || len(req.search.NativeWindowRows) == 0 || req.SurfaceLayout == nil || !req.SurfaceLayout.ExpandAdjacent ||
		req.Setting.EnableIntermediateBuffer || req.Setting.EnableFlowMonitor || req.Setting.UseMixed {
		return false
	}
	zone, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	if !ok || zone.tier != 1 || zone.position != "center" || !largeDistributorField(input) {
		return false
	}
	repeated := false
	for _, p := range req.productions {
		if p.MachineCount >= req.search.LargeLayoutThreshold {
			repeated = true
			break
		}
	}
	rows := req.search.NativeWindowRows[0]
	if !repeated || rows <= 0 {
		return false
	}
	belt, err := transport.BeltCapacityRat(req.Setting.BeltLv)
	if err != nil {
		return false
	}
	arm, err := transport.InserterCapacityRat(req.Setting.InserterLv, 1)
	if err != nil {
		return false
	}
	room := exact.Min(belt, exact.Mul(exact.Int(3), arm))
	for _, raw := range req.Plan.RawInputs {
		rate, err := quant.ItemRateExact(raw)
		if err != nil || !exact.IsPositive(rate) {
			continue
		}
		if !req.Setting.DisableVerticalBelts {
			rows = req.search.NativeWindowRows[0]
		}
		faces := rateCeilCount(exact.MustQuo(rate, room))
		if faces >= rows {
			return true
		}
		rows -= faces
		boxes := (faces + 1) / 2
		if boxes > (rows-1)/3 {
			return true
		}
		rows -= 3 * boxes
	}
	return false
}

// nativeDistributorBoxSeed 职责：从已有首组选出按轮廓面积排序的原生密铺策略。
// 使用：送料箱面较多时先放长排再填入箱组。边界：不提拔街道、地面或依赖失败的备用方案。
func nativeDistributorBoxSeed(specs []DistributorCandidateSpec) (DistributorCandidateSpec, bool) {
	for _, spec := range specs {
		if spec.Topology == DistributorDenseBlackbox && !spec.Street && !spec.Ground && !spec.LargeField && spec.Order == 2 && len(spec.Fallback.AfterGroups) == 0 && spec.ProductionPacking == (ProductionPackingOptions{}) {
			spec.GroupID = distributorBoxGroup
			spec.LargeField = true
			return spec, true
		}
	}
	return DistributorCandidateSpec{}, false
}

// PrioritizeBoxRefinements 职责：对箱面紧张的原生胜者，先试原排内的缩带及同料箱面匹配。
// 使用：仅在配送短带候选全部派生后稳定移到前列。边界：短带胜者不重复试算相同实物，其它规格完整保留。
func (winner DistributorCandidateSpec) PrioritizeBoxRefinements(variants []DistributorCandidateSpec) []DistributorCandidateSpec {
	if !winner.LargeField || !winner.nativeBoxAssembly() || winner.Topology != DistributorDenseBlackbox || winner.Street || winner.Ground {
		return variants
	}
	if winner.GroupID == distributorShortBoxGroup {
		variants = slices.DeleteFunc(variants, func(v DistributorCandidateSpec) bool {
			return v.ID == winner.ID && v.GroupID == winner.GroupID && v.ProductionPacking == winner.ProductionPacking
		})
	}
	short, match := winner.ProductionPacking, winner.ProductionPacking
	short.ShortBelts = true
	match.MatchInputs = true
	first := 0
	for _, target := range []ProductionPackingOptions{short, match} {
		for i := first; i < len(variants); i++ {
			v := variants[i]
			if v.ID != winner.ID || v.GroupID != winner.GroupID || v.ProductionPacking != target {
				continue
			}
			copy(variants[first+1:i+1], variants[first:i])
			variants[first] = v
			first++
			break
		}
	}
	return variants
}
