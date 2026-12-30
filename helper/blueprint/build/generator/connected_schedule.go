package generator

// 文件职责：在直连密铺候选较多时，让街道分流与普通分流在同一搜索时限内都有机会完成。
// 使用：只重排当前窗口的下标。边界：不扩大窗口、减少候选、延长期限或改动几何评分；几何同分仍采用原规格表顺序。

import (
	"context"
	"reflect"

	core "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/workflow"
)

// connectedSearchIndices 职责：让大窗口的首批同时覆盖普通排布、均衡分流、容量分流和街道分流。
// 使用：只调整同一供料组内长串相似候选的试装顺序。边界：短窗口、特殊前缀、追加恢复策略和原始裁决下标不变。
func connectedSearchIndices(specs []core.ConnectedCandidateSpec) []candidateIndex {
	result := make([]candidateIndex, len(specs))
	for i := range specs {
		result[i].Index = i
	}
	for start := 0; start < len(specs); {
		s := specs[start]
		if !regularConnectedSpec(s) {
			start++
			continue
		}
		end := start + 1
		for end < len(specs) && regularConnectedSpec(specs[end]) && specs[end].LegacyInputs == s.LegacyInputs && specs[end].CascadeModel == s.CascadeModel {
			end++
		}
		scheduleConnectedGroup(specs[start:end], result[start:end], start)
		start = end
	}
	return result
}

// regularConnectedSpec 职责：隔离需按原序执行的特殊规格。使用：切分直连搜索组。边界：不越过保底排布或独立的后处理候选。
func regularConnectedSpec(s core.ConnectedCandidateSpec) bool {
	return !s.IntermediateStacks && !s.EquatorialRows && !s.DirectRails && s.IndependentCells == 0 && s.MachineDirect == nil && s.MallCells.MachinesPerCell == 0 && !s.GroundRow && !s.BufferedShelf && !s.TurnNativeRows && !s.PolarNorthAnchor && !s.BentRows && !s.TranslateCompact && !s.PairedOutputs
}

// scheduleConnectedGroup 职责：按走线家族轮换早期名额。使用：普通分流组至少跨十二个规格时，提前覆盖不同分流方向。
// 边界：保留首批常规排布及同型号街道的朝向顺序，其余规格只后移，不增删。街道分流优先覆盖 39 型的不同朝向。
func scheduleConnectedGroup(specs []core.ConnectedCandidateSpec, result []candidateIndex, offset int) {
	first, street := -1, -1
	for i, s := range specs {
		if !s.ProducerSplits {
			continue
		}
		if !s.Street && first < 0 {
			first = i
		}
		if s.Street && street < 0 {
			street = i
		}
	}
	if first < 0 || street-first < 12 {
		return
	}
	start := first + 3
	if first >= 20 {
		start = 4
	}
	write := start
	used := make([]bool, len(specs))
	emit := func(i int) {
		if i >= start && !used[i] {
			result[write].Index = offset + i
			write++
			used[i] = true
		}
	}
	if first >= 20 {
		// 容量优先和均衡各保留一个型号组，避免同一跨度的所有排列在时限前占满队列。
		for i := first; i < first+6; i++ {
			emit(i)
		}
		for i := street; i < len(specs); i++ {
			if s := specs[i]; s.Street && s.ProducerSplits && s.SplitterModel == 39 {
				emit(i)
			}
		}
		// 直供街道仍有独立试装机会。先取一组朝向，再补其它分流器。
		count := 0
		for i := start; i < first && count < 4; i++ {
			if specs[i].Street {
				emit(i)
				count++
			}
		}
	}
	for i := street; i < len(specs); i++ {
		if specs[i].Street && specs[i].ProducerSplits {
			emit(i)
		}
	}
	for i := start; i < len(specs); i++ {
		emit(i)
	}
}

// connectedIndexProvider 职责：对已截取的直连规格窗口生成独立下标表。使用：普通入口和集中入口共用。边界：短窗口只读长度，不复制规格。
func connectedIndexProvider(key workflow.ArtifactKey[[]core.ConnectedCandidateSpec]) workflow.StateProvider {
	return workflow.StateProvider{Name: "connected.candidates", Type: reflect.TypeFor[[]candidateIndex](), Requires: []workflow.Artifact{key.Ref()}, Resolve: func(_ context.Context, s *workflow.StepContext) (any, error) {
		n, err := workflow.ListLength(s, key)
		if err != nil {
			return nil, err
		}
		if n < 13 {
			ids := make([]candidateIndex, n)
			for i := range ids {
				ids[i].Index = i
			}
			return ids, nil
		}
		specs, err := workflow.Read(s, key)
		if err != nil {
			return nil, err
		}
		return connectedSearchIndices(specs), nil
	}}
}

// connectedPasses 职责：独立分区、同轴机排、缓存直通和赤道行阵可先行验收。使用：把原区间切成连续的半开区间。边界：保留非零起点和限长，不为单个候选制造空的后备轮次。
func connectedPasses(window candidateWindowArgs, n int, first core.ConnectedCandidateSpec, secondStack bool) []candidateWindowArgs {
	if n < 2 || window.Start != 0 || window.Limit == 1 || (first.IndependentCells < 2 && !first.EquatorialRows && !first.DirectRails && !first.IntermediateStacks) {
		return []candidateWindowArgs{window}
	}
	rest := candidateWindowArgs{Start: 1}
	if window.Limit > 1 {
		rest.Limit = window.Limit - 1
	}
	// 同一物料方案可有两种已配置的接驳方式。仅在第二项确为直通规格时独立试装，
	// 原窗口从紧随其后的下标继续，用户的显式限长不变。
	if first.IntermediateStacks && secondStack && n > 2 && window.Limit != 2 {
		rest.Start++
		if rest.Limit > 0 {
			rest.Limit--
		}
		return []candidateWindowArgs{{Limit: 1}, {Start: 1, Limit: 1}, rest}
	}
	return []candidateWindowArgs{{Limit: 1}, rest}
}

// independentCellProvider 职责：读取表面窗口及起始规格，决定是否分轮。使用：原始列表只做长度与单项投影。边界：不提前复制规格全集或改动获准选区。
func independentCellProvider(key workflow.ArtifactKey[[]core.ConnectedCandidateSpec], scope workflow.ArtifactKey[candidateWindowArgs]) workflow.StateProvider {
	return workflow.StateProvider{Name: "connected.passes", Type: reflect.TypeFor[[]candidateWindowArgs](), Requires: []workflow.Artifact{key.Ref(), scope.Ref()}, Resolve: func(_ context.Context, s *workflow.StepContext) (any, error) {
		window, err := workflow.Read(s, scope)
		if err != nil {
			return nil, err
		}
		if err := validateCandidateWindow(window); err != nil {
			return nil, err
		}
		n, err := workflow.ListLength(s, key)
		if err != nil {
			return nil, err
		}
		var first core.ConnectedCandidateSpec
		if n > 1 && window.Start == 0 && window.Limit != 1 {
			first, err = workflow.ReadItem(s, key, 0)
			if err != nil {
				return nil, err
			}
		}
		secondStack := false
		if first.IntermediateStacks && n > 2 && window.Limit != 2 {
			second, err := workflow.ReadItem(s, key, 1)
			if err != nil {
				return nil, err
			}
			secondStack = second.IntermediateStacks
		}
		return connectedPasses(window, n, first, secondStack), nil
	}}
}

// SelectConnectedPass 职责：选择本轮直连候选。使用：按表面窗口原始坐标直接截取。边界：不改写上层窗口，不改变候选预算。
func (t *toolset) SelectConnectedPass(ctx context.Context, s *workflow.StepContext, args candidateWindowArgs) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return stageCandidateWindow(s, t.keys.connected, args)
}
