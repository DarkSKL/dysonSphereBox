package build

// 文件职责：为可移动的生产排增加以生产设备位置为依据的排布候选。
// 使用：独立优化阶段为直连、配送黑盒及物流塔黑盒派生紧排规格。
// 边界：不扩充原候选表，不运行装配，紧排方案须完成相同的接线、球面和终检步骤。

import "context"

// productionPackingKey 职责：隔离当前候选的机排摆放和回流端口策略；使用：行装配与空间搜索；边界：仅在当前候选上下文生效。
type productionPackingKey struct{}

// ProductionPackingOptions 职责：独立控制行内接驳与全厂摆放；使用：完整候选在相同产量和运力下比较占地；边界：零值沿用原装配。
type ProductionPackingOptions struct {
	// CompactPorts 职责：按真实接头和障碍选择接口位置；使用：回流排及地面接驳；边界：不指定机排排序。
	CompactPorts bool `json:"compactPorts,omitempty"`
	// ClusterRows 职责：先摆生产设备与塔，再就近接入附属设施；使用：全场轮廓搜索；边界：既有端口也可参与该摆放。
	ClusterRows bool `json:"clusterRows,omitempty"`
}

// apply 职责：将当前规格的几何选项绑定到其装配上下文；使用：共同生产排入口；边界：基线不改上游上下文。
func (options ProductionPackingOptions) apply(ctx context.Context) context.Context {
	if options == (ProductionPackingOptions{}) {
		return ctx
	}
	return context.WithValue(ctx, productionPackingKey{}, options)
}

// productionPackingOptions 职责：读取候选级几何选择；使用：端口与摆放各取所需；边界：缺省保持原有算法。
func productionPackingOptions(ctx context.Context) ProductionPackingOptions {
	if ctx == nil {
		return ProductionPackingOptions{}
	}
	options, _ := ctx.Value(productionPackingKey{}).(ProductionPackingOptions)
	return options
}

// compactProductionLayout 职责：判定是否先摆生产主体；使用：全厂单元定位；边界：与端口缩短独立。
func compactProductionLayout(ctx context.Context) bool {
	return productionPackingOptions(ctx).ClusterRows
}

// compactProductionPorts 职责：判定是否按真实占位收紧接头；使用：行回流和厂界入口；边界：保留净空、优先槽和出货能力。
func compactProductionPorts(ctx context.Context) bool {
	return productionPackingOptions(ctx).CompactPorts
}

// HasProductionPackingChoices 职责：判定一次请求是否有多台制造设备可比较间距；使用：独立优化和成品评分；边界：内部物流实验模式和单机沿用既有流程。
func (req Request) HasProductionPackingChoices() bool {
	return req.Mode >= 1 && req.Mode <= 4 && req.Plan.MachineCount > 1
}

// productionPackingSeed 职责：标识一个基础布局族中有实际差异的紧排起点；使用：避免按每个软列高重复派发同一策略；边界：互不兼容的物理门、供料组及行阵各自保留。
type productionPackingSeed struct {
	family string
	model  int16
	shelf  bool
}

// productionPackingSeedLimit 职责：限定优化阶段的物理起点数；使用：所有物流族；边界：每个起点只比较三种紧排选项。
const productionPackingSeedLimit = 4

// productionPackingVariants 职责：先派生已选规格，再补少量不同物理起点；使用：完整原搜索结束后；
// 边界：仅返回优化规格，不重新执行基线，已使用紧排的规格也不重复运行。
func productionPackingVariants[T any](req Request, winner *T, base []T, field func(*T) (productionPackingSeed, *ProductionPackingOptions)) []T {
	if !req.HasProductionPackingChoices() {
		return nil
	}
	seen := map[productionPackingSeed]bool{}
	var result []T
	add := func(spec T) {
		key, options := field(&spec)
		if options == nil || *options != (ProductionPackingOptions{}) || seen[key] {
			return
		}
		seen[key] = true
		for _, variant := range [...]ProductionPackingOptions{{CompactPorts: true}, {CompactPorts: true, ClusterRows: true}, {ClusterRows: true}} {
			*options = variant
			result = append(result, spec)
		}
	}
	if winner != nil {
		add(*winner)
	}
	for _, spec := range base {
		if len(seen) >= productionPackingSeedLimit {
			break
		}
		add(spec)
	}
	return result
}

// ConnectedProductionPackingVariants 职责：派生直连紧排规格；使用：原直连列表或其获选规格；边界：单机直递、街道等采用独立的布局机制。
func ConnectedProductionPackingVariants(input *PreparedInput, winner *ConnectedCandidateSpec, base []ConnectedCandidateSpec) []ConnectedCandidateSpec {
	return productionPackingVariants(input.request, winner, base, func(spec *ConnectedCandidateSpec) (productionPackingSeed, *ProductionPackingOptions) {
		if spec.MachineDirect != nil || spec.MallCells.MachinesPerCell > 0 || spec.Street || spec.ProducerSplits || spec.BentRows {
			return productionPackingSeed{}, nil
		}
		return productionPackingSeed{family: string(spec.InputGroup()), model: spec.CascadeModel, shelf: spec.SpatialRows}, &spec.ProductionPacking
	})
}

// DistributorProductionPackingVariants 职责：派生配送紧排规格；使用：原配送组或其获选规格；边界：只扩展能移动的黑盒或普通行阵。
func DistributorProductionPackingVariants(input *PreparedInput, winner *DistributorCandidateSpec, base []DistributorCandidateSpec) []DistributorCandidateSpec {
	if input.request.Mode != 2 {
		return nil
	}
	return productionPackingVariants(input.request, winner, base, func(spec *DistributorCandidateSpec) (productionPackingSeed, *ProductionPackingOptions) {
		if spec.Street || spec.LargeField || spec.Topology != DistributorDenseBlackbox && spec.Topology != DistributorStandardField {
			return productionPackingSeed{}, nil
		}
		return productionPackingSeed{family: spec.GroupID, model: spec.CascadeModel, shelf: spec.RowPacking}, &spec.ProductionPacking
	})
}

// StationProductionPackingVariants 职责：派生塔黑盒紧排规格；使用：原塔试装组或其获选规格；边界：固定、街道和工序专用模板保持原规格。
func StationProductionPackingVariants(input *PreparedInput, winner *StationCandidateSpec, base []StationCandidateSpec) []StationCandidateSpec {
	return productionPackingVariants(input.request, winner, base, func(spec *StationCandidateSpec) (productionPackingSeed, *ProductionPackingOptions) {
		if spec.Kind != "blackbox" || spec.Street || spec.HubModules || spec.BranchChains || spec.Quadrants {
			return productionPackingSeed{}, nil
		}
		return productionPackingSeed{family: spec.ProductionTrialClass(), model: spec.CascadeModel, shelf: spec.RowPacking}, &spec.ProductionPacking
	})
}
