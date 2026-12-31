package registry

// 文件职责：按实际安装版本展开依赖图，计算同身份替换后的根包引用。
// 使用：升级及作为依赖的独立根包迁移。
// 边界：缺少历史依赖证据时保留不能证明已失效的引用。

import (
	"fmt"
	"maps"
	"slices"
	"time"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/helper/modDependence/engine/domain"
)

// dependencyGraph 职责：绑定可用组件版本和按身份选择的实际引用；使用：依赖闭包展开；边界：只考虑当前根包及新方案已解析版本。
type dependencyGraph struct {
	// components 保存各版本的直接依赖清单。
	components map[string]domain.Component
	// refs 保存当前根包允许解析的组件键及其时间。
	refs referenceSet
	// identities 保存按作者和包名分组的版本候选。
	identities map[string][]string
	// replacedTargets 标记迁移中实际替换的版本，历史未变动的边不在此补做校验。
	replacedTargets map[string]bool
	// selected 保存本次解析确实选中的版本，供本批组件的依赖边使用。
	selected map[string]string
	// previous 保存该根原有的引用范围，以便未替换的组件继续沿原有依赖展开。
	previous *dependencyGraph
	// replacements 保存原组件到新组件的映射，用于迁移原本可以唯一识别的依赖边。
	replacements map[string]string
}

// makeDependencyGraph 职责：预先生成依赖身份索引；使用：解析历史记录和新方案；边界：历史同身份多版本时优先精确键。
func makeDependencyGraph(components map[string]domain.Component, refs referenceSet) dependencyGraph {
	identities := make(map[string][]string)
	for _, key := range slices.Sorted(maps.Keys(refs)) {
		if parsed, ok := domain.ParseThunderstoreKey(key); ok {
			id := parsed.Identity()
			identities[id] = append(identities[id], key)
		}
	}
	return dependencyGraph{components: components, refs: refs, identities: identities}
}

// resolveDependency 职责：把声明键匹配到已有实际版本；使用：展开根包引用；边界：本批组件沿本次选择展开，不能唯一识别的历史关联保守保留。
func (graph dependencyGraph) resolveDependency(parent string, dep api.RemoteModDependencyDTO) (string, error) {
	required, ok := domain.ParseThunderstoreKey(dep.Key)
	if graph.previous != nil && ok {
		if _, existed := graph.previous.refs[parent]; existed {
			old, err := graph.previous.resolveDependency(parent, dep)
			if err != nil {
				return "", err
			}
			if replacement := graph.replacements[old]; replacement != "" {
				old = replacement
			}
			if domain.SatisfiesThunderstoreMinimum(old, dep.Key) {
				return old, nil
			}
		} else if parentKey, valid := domain.ParseThunderstoreKey(parent); valid && graph.selected[parentKey.Identity()] == parent {
			if chosen := graph.selected[required.Identity()]; domain.SatisfiesThunderstoreMinimum(chosen, dep.Key) {
				return chosen, nil
			}
		}
	}
	if _, exists := graph.refs[dep.Key]; exists {
		return dep.Key, nil
	}
	if !ok {
		return "", nil
	}
	var matched, incompatibleReplacement string
	for _, candidate := range graph.identities[required.Identity()] {
		if !domain.SatisfiesThunderstoreMinimum(candidate, dep.Key) {
			if graph.replacedTargets[candidate] {
				incompatibleReplacement = candidate
			}
			continue
		}
		if matched != "" {
			// 模糊的历史关联作为独立种子保留，避免认定其中某个旧分支已经废弃。
			return "", nil
		}
		matched = candidate
	}
	if matched == "" && incompatibleReplacement != "" {
		return "", fmt.Errorf("版本替换后的组件 %s 无法满足仍安装的依赖最低版本 %s", incompatibleReplacement, dep.Key)
	}
	return matched, nil
}

// closure 职责：展开根包或独立历史引用的依赖；使用：迁移前后集合计算；边界：循环只遍历一次。
func (graph dependencyGraph) closure(roots referenceSet, now time.Time) (referenceSet, error) {
	result := make(referenceSet)
	var visit func(string, time.Time) error
	visit = func(key string, since time.Time) error {
		if _, seen := result[key]; seen || key == "" {
			return nil
		}
		if recorded := graph.refs[key]; !recorded.IsZero() {
			since = recorded
		}
		if since.IsZero() {
			since = now
		}
		result[key] = since
		for _, dependency := range graph.components[key].Dependencies {
			child, err := graph.resolveDependency(key, dependency)
			if err != nil {
				return err
			}
			if err := visit(child, since); err != nil {
				return err
			}
		}
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(roots)) {
		if err := visit(key, roots[key]); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// migrateReferences 职责：移除可证明只由旧分支带入的引用并展开替换后的依赖；使用：受影响的其他根包；边界：保留未知历史关联。
func migrateReferences(root, nextRoot string, previous referenceSet, current, next map[string]domain.Component, selected referenceSet, replacements map[string]string, now time.Time) (referenceSet, error) {
	history := makeDependencyGraph(current, previous)
	known, err := history.closure(referenceSet{root: previous[root]}, now)
	if err != nil {
		return nil, err
	}
	seeds := referenceSet{nextRoot: previous[root]}
	for key, since := range previous {
		if _, reached := known[key]; reached {
			continue
		}
		if replacement := replacements[key]; replacement != "" {
			if !domain.SatisfiesThunderstoreMinimum(replacement, key) {
				return nil, fmt.Errorf("历史引用 %s 缺少依赖声明，无法确认降级到 %s 仍满足要求", key, replacement)
			}
			key = replacement
		}
		seeds[key] = since
	}
	available := make(referenceSet)
	for key, since := range previous {
		if replacement := replacements[key]; replacement != "" {
			key = replacement
		}
		available[key] = since
	}
	for key, since := range selected {
		if _, exists := available[key]; !exists {
			available[key] = since
		}
	}
	graph := makeDependencyGraph(next, available)
	graph.previous, graph.replacements = &history, replacements
	graph.selected = make(map[string]string, len(selected))
	for key := range selected {
		if parsed, ok := domain.ParseThunderstoreKey(key); ok {
			graph.selected[parsed.Identity()] = key
		}
	}
	graph.replacedTargets = make(map[string]bool, len(replacements))
	for _, target := range replacements {
		graph.replacedTargets[target] = true
	}
	return graph.closure(seeds, now)
}

// mergeReferences 职责：合并迁到同一入口的组件引用；使用：独立安装的多个旧版收敛到新版本；边界：保留最早的已知引用时间。
func mergeReferences(target, additional referenceSet) {
	for key, since := range additional {
		previous, exists := target[key]
		if !exists || previous.IsZero() || !since.IsZero() && since.Before(previous) {
			target[key] = since
		}
	}
}
