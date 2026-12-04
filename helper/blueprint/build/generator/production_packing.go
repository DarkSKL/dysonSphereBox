package generator

// 文件职责：把生产紧排规格交给独立候选阶段，不占用原布局的窗口和结算时间。
// 使用：主搜索全部失败时准备紧排备用，成功时为已验收成品准备有限的比较规格。
// 边界：仅产生规格及单次装配，调度、时限、终检和择优仍归工作流。

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"DysonSphereBox/helper/blueprint"
	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/workflow"
)

// packingSpecArgs 职责：向叶候选传递可校验的精修参数；使用：引擎候选输入；边界：不携带已验收快照。
type packingSpecArgs struct {
	Specification packingSpec `json:"specification" required:"true"`
}

// packingCandidateInput 职责：把同一已批准成品的总占地传给各优化叶；使用：在工具绑定前冻结输入；
// 边界：装配使用规格，终检使用面积；减少塔数或配送器数的候选也须守住该上界。
type packingCandidateInput struct {
	// Specification 职责：携带物理布局的冻结选择；使用：单次装配；边界：不持有可变几何。
	Specification packingSpec `json:"specification"`
	// MaximumEnvelopeArea 职责：记录精修开始时的整厂总占地；使用：对照每个候选的最终 Area；边界：同组所有候选共享一个上界。
	MaximumEnvelopeArea float64 `json:"maximumEnvelopeArea"`
}

// packingSpec 职责：保存原规格下标和紧排增量；使用：单个独立装配；
// 边界：基线的塔精修可能产生原表中没有的规格，只有塔使用完整强类型载荷。
type packingSpec struct {
	Family  string                        `json:"family" required:"true" enum:"connected,distributor,station"`
	Index   int                           `json:"index" min:"0"`
	Options core.ProductionPackingOptions `json:"options"`
	Station *core.StationCandidateSpec    `json:"station,omitempty"`
}

// BeginPackingFallback 职责：在全部原候选无解后切换为紧排备用；使用：总入口的有界失败分支；
// 边界：保留原取消，不为无优化资格的任务执行第二遍原装配。
func (t *toolset) BeginPackingFallback(ctx context.Context, step *workflow.StepContext, _ emptyArgs) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	base, err := workflow.Read(step, t.keys.base)
	if err != nil {
		return err
	}
	req, err := base.RequestSnapshot()
	if err != nil {
		return err
	}
	if !req.HasProductionPackingChoices() {
		return domainFailure(ctx, step, &blueprint.Error{Code: "GEN_I_DENSITY_EQUIVALENT", Message: "此请求没有另一个紧排规格"})
	}
	return workflow.Stage(step, t.keys.packingFallback, true)
}

// packingFallbackSpecs 职责：将空的紧排备用清单映射为真实无解；使用：三类旧枚举器的独立备用；
// 边界：无候选时继续已有回退，避免将空动态列表当作配置错误。
func packingFallbackSpecs[T any](specs []T) ([]T, error) {
	if len(specs) == 0 {
		return nil, &blueprint.Error{Code: "GEN_I_DENSITY_EQUIVALENT", Message: "当前窗口没有独立紧排规格"}
	}
	return specs, nil
}

// PreparePacking 职责：从已验收成品规格及同窗口原候选表挑选紧排起点；使用：运输和表面已选定后；
// 边界：备用成功时已经试过紧排，直接保留当前成品。
func (t *toolset) PreparePacking(ctx context.Context, step *workflow.StepContext, _ emptyArgs) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fallback, err := workflow.Read(step, t.keys.packingFallback)
	if err != nil {
		return err
	}
	if fallback {
		return workflow.Stage(step, t.keys.packingSpecs, []packingSpecArgs{})
	}
	choice, err := workflow.Read(step, t.keys.choice)
	if err != nil {
		return err
	}
	input, err := workflow.Read(step, t.keys.input)
	if err != nil {
		return err
	}
	var specs []packingSpecArgs
	switch choice.Family {
	case "connected":
		base, err := workflow.Read(step, t.keys.connected)
		if err != nil {
			return err
		}
		for _, variant := range core.ConnectedProductionPackingVariants(input, &choice.Connected, base) {
			options := variant.ProductionPacking
			variant.ProductionPacking = core.ProductionPackingOptions{}
			// 已选规格的诊断副本不保存内部度量，物理种子仍取原表中的权威值。
			variant.ObjectiveBound = core.ConnectedObjectiveBound{}
			index := slices.IndexFunc(base, func(spec core.ConnectedCandidateSpec) bool {
				spec.ObjectiveBound = core.ConnectedObjectiveBound{}
				return reflect.DeepEqual(spec, variant)
			})
			if index < 0 {
				return fmt.Errorf("connected packing seed absent from the winning window")
			}
			specs = append(specs, packingSpecArgs{Specification: packingSpec{Family: choice.Family, Index: index, Options: options}})
		}
	case "distributor":
		base, err := workflow.Read(step, t.keys.distributor)
		if err != nil {
			return err
		}
		for _, variant := range core.DistributorProductionPackingVariants(input, &choice.Distributor, base) {
			index := slices.IndexFunc(base, func(spec core.DistributorCandidateSpec) bool { return spec.ID == variant.ID })
			if index < 0 {
				return fmt.Errorf("distributor packing seed absent from the winning group")
			}
			specs = append(specs, packingSpecArgs{Specification: packingSpec{Family: choice.Family, Index: index, Options: variant.ProductionPacking}})
		}
	case "station":
		base, err := workflow.Read(step, t.keys.station)
		if err != nil {
			return err
		}
		for _, spec := range core.StationProductionPackingVariants(input, &choice.Station, base) {
			specs = append(specs, packingSpecArgs{Specification: packingSpec{Family: choice.Family, Station: &spec}})
		}
	}
	return workflow.Stage(step, t.keys.packingSpecs, specs)
}

// packingSpecProvider 职责：发布具有真实类型约束的紧排参数；使用：includeCurrent 的候选项；
// 边界：通过叶输入传值，避免装配的新 choice 使基线精修表失效。
func packingSpecProvider(a artifacts) workflow.StateProvider {
	return workflow.StateProvider{
		Name: "production-packing.candidates", Type: reflect.TypeFor[[]packingCandidateInput](),
		Requires: []workflow.Artifact{a.packingSpecs.Ref(), a.approved.Ref()},
		Resolve: func(_ context.Context, step *workflow.StepContext) (any, error) {
			specs, err := workflow.Read(step, a.packingSpecs)
			if err != nil {
				return nil, err
			}
			base, err := workflow.Read(step, a.approved)
			if err != nil {
				return nil, err
			}
			area := base.Verified.Metrics().EnvelopeArea
			items := make([]packingCandidateInput, len(specs))
			for i, spec := range specs {
				items[i] = packingCandidateInput{Specification: spec.Specification, MaximumEnvelopeArea: area}
			}
			return items, nil
		},
	}
}

// packingAvailableProvider 职责：判断是否有独立优化规格；使用：根层跳过无候选时的比较；
// 边界：有效基线已验收，无额外规格时直接编码。
func packingAvailableProvider(key workflow.ArtifactKey[[]packingSpecArgs]) workflow.StateProvider {
	return workflow.StateProvider{
		Name: "production-packing.available", Type: reflect.TypeFor[bool](), Requires: []workflow.Artifact{key.Ref()},
		Resolve: func(_ context.Context, step *workflow.StepContext) (any, error) {
			specs, err := workflow.Read(step, key)
			return len(specs) > 0, err
		},
	}
}

// AssemblePacking 职责：装配一个独立紧排候选；使用：共同几何和验证子流之前；
// 边界：与基线使用同一领域入口，不跳过实体、容量、选区或形状校验。
func (t *toolset) AssemblePacking(ctx context.Context, step *workflow.StepContext, args packingSpecArgs) error {
	input, err := workflow.Read(step, t.keys.input)
	if err != nil {
		return err
	}
	ctx, err = core.WithCandidateObservation(ctx, step.Node(), step.Candidate())
	if err != nil {
		return err
	}
	spec := args.Specification
	choice := selection{Family: spec.Family}
	if choice.Family == "station" && (spec.Station == nil || spec.Station.ProductionPacking == (core.ProductionPackingOptions{})) ||
		choice.Family != "station" && (spec.Station != nil || spec.Options == (core.ProductionPackingOptions{})) {
		return fmt.Errorf("invalid production packing specification")
	}
	var assembly core.AssemblySnapshot
	switch choice.Family {
	case "connected":
		base, readErr := workflow.Read(step, t.keys.connected)
		if readErr != nil {
			return readErr
		}
		if spec.Index < 0 || spec.Index >= len(base) {
			return fmt.Errorf("connected packing seed index out of range")
		}
		choice.Connected = base[spec.Index]
		choice.Connected.ProductionPacking = spec.Options
		if err = recordSpecification(step, choice.Family, choice.Connected); err == nil {
			assembly, err = core.AssembleConnectedCandidate(ctx, input, choice.Connected)
		}
	case "distributor":
		base, readErr := workflow.Read(step, t.keys.distributor)
		if readErr != nil {
			return readErr
		}
		if spec.Index < 0 || spec.Index >= len(base) {
			return fmt.Errorf("distributor packing seed index out of range")
		}
		choice.Distributor = base[spec.Index]
		choice.Distributor.ProductionPacking = spec.Options
		if err = recordSpecification(step, choice.Family, choice.Distributor); err == nil {
			assembly, err = core.AssembleDistributorCandidate(ctx, input, choice.Distributor)
		}
	case "station":
		choice.Station = *spec.Station
		if err = recordSpecification(step, choice.Family, choice.Station); err == nil {
			assembly, err = core.AssembleStationCandidate(ctx, input, choice.Station)
		}
	default:
		return fmt.Errorf("unsupported production packing family %q", choice.Family)
	}
	if err != nil {
		return domainFailure(ctx, step, err)
	}
	if err := workflow.Stage(step, t.keys.choice, choice); err != nil {
		return err
	}
	return workflow.Stage(step, t.keys.geometryStages.assembly, assembly)
}
