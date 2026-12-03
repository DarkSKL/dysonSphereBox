package build

// 文件职责：为大型球面配送黑盒组织可先试算的地面机排和有限装箱策略。
// 使用：配送候选枚举、装配及球面窗口排序；边界：复用原容量、产量与终检，小厂沿用原搜索。

import (
	"context"
	"time"

	"DysonSphereBox/helper/blueprint"
)

// largeDistributorFieldKey 职责：传递大厂几何策略；使用：单候选装配；边界：生命周期仅限该候选。
type largeDistributorFieldKey struct{}

// largeDistributorAssembly 职责：读取当前候选装箱策略；使用：机器行和装箱；边界：缺省沿用原策略。
func largeDistributorAssembly(ctx context.Context) (DistributorCandidateSpec, bool) {
	field, ok := ctx.Value(largeDistributorFieldKey{}).(DistributorCandidateSpec)
	return field, ok
}

// largeDistributorField 职责：识别适用优先组的大型配送厂；使用：枚举及装配资格检查；边界：不插入极区或高纬小厂候选。
func largeDistributorField(input *PreparedInput) bool {
	req := input.request
	if req.Mode != 2 || req.Plan.MachineCount < req.search.LargeLayoutThreshold || req.SurfaceLayout == nil || req.SurfaceLayout.Mode == "planar" {
		return false
	}
	if req.Density == densityStandard {
		return req.SurfaceLayout.Mode == "autoTropic"
	}
	selection, ok := densityLatitudeSelectionFor(req.SurfaceLayout.LatitudeZone)
	return ok && selection.tier <= 3 && req.SurfaceLayout.polarRoot && input.geometry.ExpandAdjacent
}

// prioritizeLargeDistributor 职责：先试有限的大厂独立机排，失败时恢复原组；使用：候选规格验证前；边界：仅启用现有密度的黑盒，不覆盖显式禁用的拓扑。
func prioritizeLargeDistributor(input *PreparedInput, specs []DistributorCandidateSpec) []DistributorCandidateSpec {
	if !largeDistributorField(input) {
		return specs
	}
	for _, spec := range specs {
		if spec.Topology != DistributorStandardField && (spec.Topology != DistributorDenseBlackbox || spec.Street || spec.Ground) {
			continue
		}
		lead := DistributorCandidateSpec{Topology: spec.Topology, GroupID: "large-distributor-field", LargeField: true, Scale: 1.2, Order: 3}
		lead.Ground = spec.Topology == DistributorDenseBlackbox
		if !lead.Ground {
			lead.LatitudeFactor = .74
		}
		for i := range specs {
			if len(specs[i].Fallback.AfterGroups) == 0 {
				specs[i].Fallback = distributorFallback([]string{lead.GroupID})
			}
		}
		return append(largeDistributorLeadingSpecs(input, lead, specs), specs...)
	}
	return specs
}

// largeDistributorLeadingSpecs 职责：优先试装监测产线已有的消费端排序；使用：大型普通配送；边界：只派生一项紧凑规格，失败后用带投影余量的地面方案。
func largeDistributorLeadingSpecs(input *PreparedInput, lead DistributorCandidateSpec, specs []DistributorCandidateSpec) []DistributorCandidateSpec {
	if lead.Topology == DistributorStandardField && input.request.Setting.EnableFlowMonitor {
		for _, spec := range specs {
			if spec.Topology == DistributorStandardField && spec.ConsumerFirst && !spec.RowPacking {
				spec.GroupID = "large-distributor-compact"
				spec.LargeField, spec.Compact = true, true
				spec.Fallback = DistributorFallback{}
				lead.Fallback = distributorFallback([]string{spec.GroupID})
				return []DistributorCandidateSpec{spec, lead}
			}
		}
	}
	return []DistributorCandidateSpec{lead}
}

// assembleCompactLargeDistributor 职责：限制紧凑候选的装配投入；使用：监测流量的大型普通配送；边界：局部超时使用常规候选回退，已完成装配仍需独立终检。
func (b *builder) assembleCompactLargeDistributor(ctx context.Context, input *PreparedInput, scale float64) error {
	trial, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	err := b.assembleDenseFlyBlackbox(trial, input.request, input.dataset, scale, false)
	if trial.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		return &blueprint.Error{Code: "GEN_E_LAYOUT", Message: "紧凑配送布局已用尽本轮装配时间"}
	}
	return err
}

// largeDistributorContour 职责：为普通大厂的静态实体及伸缩臂保留球面投影余量；使用：局部单元装箱；边界：仅影响单元间净空，不改变实际碰撞盒。
func largeDistributorContour(contour packingContour, standard bool) packingContour {
	if !standard {
		return paddedHubContour(contour)
	}
	for i, shape := range contour.shapes {
		clearance := 0.
		switch shape.kind {
		case "static":
			clearance = .50
		case "inserter":
			clearance = .22
		default:
			continue
		}
		box := shape.box
		box.HalfSize[0] += clearance
		box.HalfSize[2] += clearance
		contour.shapes[i] = boxPackingShape(shape.kind, box)
	}
	return contour
}

// configureLargeDistributorRows 职责：为大型黑盒设置独立整机容量行；使用：实际机排装配前；边界：紧凑候选保留所选行长，所有候选沿用请求密度和运输容量。
func (b *builder) configureLargeDistributorRows(compact bool) {
	policy := *b.policy
	policy.groundRowGeometry = true
	if policy.density == densityStandard {
		// 大厂独立轨先保留每组真实带端，避免面对面的机器共用同一个贴边抓取点。
		policy.sharedSupply, policy.neighborPacking = false, false
	}
	b.policy = &policy
	if !compact {
		b.denseMaxSpan = 36
	}
}
