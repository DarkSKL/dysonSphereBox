package resolve

// 文件职责：为一次安装解析完整组件图。
// 使用：文件准备前生成按依赖优先排列的组件列表。
// 边界：只消费安装快照和目录数据，文件是否可复用由执行方确认。

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
)

const (
	// maxDepth 职责：限制递归深度；使用：入栈时检查；边界：主包计为一层。
	maxDepth = 64
	// maxComponents 职责：限制唯一组件数；使用：首次访问时检查；边界：含主包。
	maxComponents = 1024
	// maxEdges 职责：限制依赖声明总数；使用：解析每条边前检查；边界：重复声明和框架依赖均计数。
	maxEdges = 8192
	// maxPasses 职责：限制替换依赖后重算闭包的轮次；使用：普通包出现更高最低版本时；边界：每轮且需至少提升一个已装候选。
	maxPasses = 64
)

// graph 职责：保存本次遍历的访问和版本选择状态。使用：由 ResolveWithCatalog 创建。边界：每次调用独占。
type graph struct {
	ctx       context.Context
	catalog   Catalog
	root      string
	exact     bool
	installed map[string][]domain.Component
	selected  map[string]domain.Component
	promoted  map[string]domain.Component
	reviewed  map[string]bool
	// required 保存本轮闭包的最低版本声明，供重算判断暂选版本能否回退。
	required map[string][]string
	queries  map[queryKey]queryResult
	queue    []domain.Component
	edges    int
	retry    bool
	limitErr error
}

// Resolve 职责：通过项目市场目录解析主包及其依赖。使用：安装引擎入口。边界：兼容按无版本身份或完整组件键索引的安装快照，根组件位于输出末尾。
func Resolve(ctx context.Context, pack api.RemoteModPackageDTO, installed map[string]domain.Component) ([]domain.Component, error) {
	return ResolveWithCatalog(ctx, pack, installed, NewCatalog())
}

// ResolveWithCatalog 职责：通过指定目录解析主包及其依赖。使用：离线或确定性测试。边界：普通包优先复用本地，整合包使用精确版本。
func ResolveWithCatalog(ctx context.Context, pack api.RemoteModPackageDTO, installed map[string]domain.Component, catalog Catalog) ([]domain.Component, error) {
	if err := domain.Check(ctx); err != nil {
		return nil, err
	}
	if err := domain.Validate(pack); err != nil {
		return nil, err
	}
	root := domain.FromPackage(pack.Key, pack)
	if pack.Source == source.ModSourceManual {
		return []domain.Component{root}, nil
	}
	parsed, _ := domain.ParseThunderstoreKey(pack.Key)
	identity := parsed.Identity()
	candidates := indexInstalled(installed)
	if saved, ok := installedCandidate(candidates[identity], pack.Key, true); ok && saved.ComponentKey == pack.Key {
		root.ReuseExisting = true
		if root.DownloadURL == "" {
			root.DownloadURL = saved.DownloadURL
		}
		if pack.Dependencies == nil {
			root.Dependencies = saved.Dependencies
		}
	}
	g := graph{
		ctx: ctx, catalog: catalog, root: pack.Key, installed: candidates,
		promoted: make(map[string]domain.Component), reviewed: make(map[string]bool), queries: make(map[queryKey]queryResult),
	}
	if root.ReuseExisting {
		var err error
		root, err = g.recoverDependencies(root)
		if err != nil {
			return nil, err
		}
	}
	for _, tag := range pack.Tags {
		if strings.EqualFold(strings.TrimSpace(tag), "Modpacks") {
			g.exact = true
			break
		}
	}
	for range maxPasses {
		g.selected = make(map[string]domain.Component)
		g.required = make(map[string][]string)
		g.queue, g.edges, g.retry, g.limitErr = nil, 0, false, nil
		err := g.visit(identity, root, 1)
		if cancelled := domain.Check(ctx); cancelled != nil {
			return nil, cancelled
		}
		if g.limitErr != nil {
			return nil, g.limitErr
		}
		if g.retry || g.reviewPromotions() {
			continue
		}
		if err != nil {
			return nil, err
		}
		return g.queue, nil
	}
	return nil, fmt.Errorf("模组依赖版本调整超过 %d 轮，请检查依赖清单", maxPasses)
}

// 职责：在展开依赖前记录所选版本并按后序添加组件。使用：根包和新选中依赖共用。边界：回边仍需检查版本，每个组件只入队一次。
func (g *graph) visit(identity string, component domain.Component, depth int) error {
	g.selected[identity] = component
	var firstErr error
	for _, dep := range component.Dependencies {
		if err := g.dependency(identity, dep, depth+1); err != nil {
			if g.exact || g.limitErr != nil || domain.Check(g.ctx) != nil {
				return fmt.Errorf("解析 %q 的依赖：%w", component.ComponentKey, err)
			}
			// 继续读取同轮的其他分支，较高需求可能替换含错误依赖的本地版本。
			if firstErr == nil {
				firstErr = fmt.Errorf("解析 %q 的依赖：%w", component.ComponentKey, err)
			}
		}
	}
	g.queue = append(g.queue, component)
	return firstErr
}

// 职责：检查及去重一条依赖边。使用：遍历所选版本的直接依赖。边界：框架组件由安装入口单独安装。
func (g *graph) dependency(parent string, dep api.RemoteModDependencyDTO, depth int) error {
	if err := domain.Check(g.ctx); err != nil {
		return err
	}
	g.edges++
	if g.edges > maxEdges {
		g.limitErr = fmt.Errorf("模组依赖声明超过 %d 条", maxEdges)
		return g.limitErr
	}
	if dep.Source != "" && dep.Source != source.ModSourceThunderstore {
		return fmt.Errorf("无效的 Thunderstore 依赖：%q", dep.Key)
	}
	if err := domain.Validate(api.RemoteModPackageDTO{
		Key: dep.Key, Source: source.ModSourceThunderstore, Namespace: dep.Namespace, Name: dep.Name, Version: dep.Version,
	}); err != nil {
		return err
	}
	parsed, _ := domain.ParseThunderstoreKey(dep.Key)
	if domain.IsBepInEx(parsed.Namespace, parsed.Name) {
		return nil
	}
	identity := parsed.Identity()
	if !g.exact {
		g.required[identity] = append(g.required[identity], dep.Key)
	}
	if selected, ok := g.selected[identity]; ok {
		key := selected.ComponentKey
		switch {
		case !domain.SamePackage(key, dep.Key):
			return fmt.Errorf("依赖身份冲突：%q / %q", key, dep.Key)
		case identity == parent:
			return fmt.Errorf("组件依赖自身：%q", dep.Key)
		case g.exact && !domain.SameThunderstoreVersion(key, dep.Key):
			return fmt.Errorf("整合包依赖要求同一模组的不同版本：%q / %q", key, dep.Key)
		case !g.exact && !domain.SatisfiesThunderstoreMinimum(key, dep.Key):
			if !selected.ReuseExisting || key == g.root {
				return fmt.Errorf("已选组件 %q 无法满足依赖 %q 的最低版本，请升级依赖后重试", key, dep.Key)
			}
			return g.promote(identity, dep.Key)
		default:
			return nil
		}
	}
	if depth > maxDepth || len(g.selected) >= maxComponents {
		g.limitErr = fmt.Errorf("模组依赖图超过深度或组件数上限：%q", dep.Key)
		return g.limitErr
	}
	item, err := g.selectComponent(identity, dep.Key)
	if err != nil {
		if item.ReuseExisting {
			g.selected[identity] = item
		}
		return err
	}
	return g.visit(identity, item, depth)
}

// 职责：选定可复用组件或请求目录版本。使用：组件首次出现时。边界：历史清单未知时仅回查已安装版本，保留已知空清单。
func (g *graph) selectComponent(identity, key string) (domain.Component, error) {
	if upgraded, ok := g.promoted[identity]; ok && domain.SamePackage(upgraded.ComponentKey, key) {
		if !domain.SatisfiesThunderstoreMinimum(upgraded.ComponentKey, key) {
			if !upgraded.ReuseExisting {
				return domain.Component{}, fmt.Errorf("最新可用组件 %q 无法满足依赖 %q 的最低版本", upgraded.ComponentKey, key)
			}
			if err := g.promote(identity, key); err != nil {
				return domain.Component{}, err
			}
			return g.promoted[identity], nil
		}
		return upgraded, nil
	}
	return g.chooseComponent(identity, key)
}

// 职责：在已安装候选与目录版本中选择组件；使用：首次访问或提高最低版本时；边界：旧清单未知时只查原版本。
func (g *graph) chooseComponent(identity, key string) (domain.Component, error) {
	saved, found := installedCandidate(g.installed[identity], key, g.exact)
	if found {
		saved.PackageKey = g.root
		saved.ReuseExisting = true
		if err := domain.Validate(componentPackage(saved)); err != nil {
			return saved, err
		}
		return g.recoverDependencies(saved)
	}
	pack, err := g.query(key, g.exact)
	if err != nil {
		if local := g.installed[identity]; !g.exact && len(local) > 0 && domain.Check(g.ctx) == nil {
			return domain.Component{}, fmt.Errorf("已安装组件 %q 无法满足依赖 %q 的最低版本，且无法查询升级：%w", local[0].ComponentKey, key, err)
		}
		return domain.Component{}, err
	}
	if !g.exact && !domain.SatisfiesThunderstoreMinimum(pack.Key, key) {
		return domain.Component{}, fmt.Errorf("最新可用组件 %q 无法满足依赖 %q 的最低版本，请升级依赖后重试", pack.Key, key)
	}
	return domain.FromPackage(g.root, *pack), nil
}

// 职责：补全历史未记录的直接依赖；使用：已安装根和共享组件复用；边界：只查实际安装版本，保留已确认的空清单。
func (g *graph) recoverDependencies(component domain.Component) (domain.Component, error) {
	if component.Dependencies != nil {
		return component, nil
	}
	pack, err := g.query(component.ComponentKey, true)
	if err != nil {
		return component, fmt.Errorf("无法恢复已安装组件 %q 的依赖清单：%w", component.ComponentKey, err)
	}
	component.Dependencies = domain.FromPackage(g.root, *pack).Dependencies
	if component.DownloadURL == "" {
		component.DownloadURL = pack.DownloadURL
	}
	return component, nil
}

// 职责：替换无法满足更高要求的已装依赖；使用：同一轮遇到更高下限时；边界：下一轮重建闭包，校验替换版本的全部依赖。
func (g *graph) promote(identity, key string) error {
	if selected := g.promoted[identity]; domain.SatisfiesThunderstoreMinimum(selected.ComponentKey, key) {
		return nil
	}
	item, err := g.chooseComponent(identity, key)
	if err != nil {
		return fmt.Errorf("无法选择满足依赖 %q 最低版本的组件：%w", key, err)
	}
	g.promoted[identity] = item
	g.retry = true
	return nil
}

// 职责：撤掉已从本轮闭包消失的升级约束；使用：返回解析结果或错误前；边界：同一组件只尝试恢复一次，防止分支反复切换。
func (g *graph) reviewPromotions() bool {
	changed := false
	for identity, promoted := range g.promoted {
		if _, selected := g.selected[identity]; !selected {
			delete(g.promoted, identity)
			continue
		}
		if g.reviewed[identity] {
			continue
		}
		for _, saved := range g.installed[identity] {
			if domain.SameThunderstoreVersion(saved.ComponentKey, promoted.ComponentKey) ||
				!domain.SatisfiesThunderstoreMinimum(promoted.ComponentKey, saved.ComponentKey) ||
				slices.ContainsFunc(g.required[identity], func(key string) bool {
					return !domain.SatisfiesThunderstoreMinimum(saved.ComponentKey, key)
				}) {
				continue
			}
			g.reviewed[identity] = true
			delete(g.promoted, identity)
			changed = true
			break
		}
	}
	return changed
}

// 职责：按实际组件键整理历史安装候选；使用：开始解析时；边界：保留旧索引首选项，附加历史版本仅作候补。
func indexInstalled(installed map[string]domain.Component) map[string][]domain.Component {
	index := make(map[string][]domain.Component)
	seen := make(map[string]bool)
	for _, key := range slices.Sorted(maps.Keys(installed)) {
		item := installed[key]
		parsed, ok := domain.ParseThunderstoreKey(item.ComponentKey)
		if !ok || item.Source != source.ModSourceThunderstore || seen[item.ComponentKey] {
			continue
		}
		seen[item.ComponentKey] = true
		id := parsed.Identity()
		index[id] = append(index[id], item)
	}
	for id, items := range index {
		preferred := installed[id].ComponentKey
		if preferred == "" {
			preferred = installed[domain.Identity(items[0].ComponentKey)].ComponentKey
		}
		for n := range items {
			if items[n].ComponentKey == preferred {
				items[0], items[n] = items[n], items[0]
				break
			}
		}
		index[id] = items
	}
	return index
}

// 职责：在已安装版本中选择当前边允许的候选；使用：普通复用和精确锁版；边界：优先使用与精确请求键一致的历史行。
func installedCandidate(items []domain.Component, key string, exact bool) (domain.Component, bool) {
	var matched domain.Component
	for _, item := range items {
		if !exact && domain.SatisfiesThunderstoreMinimum(item.ComponentKey, key) || exact && domain.SameThunderstoreVersion(item.ComponentKey, key) {
			if !exact || item.ComponentKey == key {
				return item, true
			}
			matched = item
		}
	}
	return matched, matched.ComponentKey != ""
}
