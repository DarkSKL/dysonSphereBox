package workflow

// 文件职责：为一次候选归约提供只读且相互隔离的比较范围。
// 使用：允许领域层把同组已通过的证据作为后续候选的严格下界检查依据。
// 边界：不发布或保存工作区，不替代受控归约。每次进入嵌套搜索或条件分组都重新分配身份。

import "context"

// ComparisonScope 职责：作为本次归约的身份；使用：同一范围内可按指针相等判断；边界：无业务字段，无调度权。
type ComparisonScope struct{ comparator string }

// comparisonScopeKey 职责：标识当前归约范围。使用：候选上下文。边界：嵌套比较会覆盖外层身份。
type comparisonScopeKey struct{}

// withComparisonScope 职责：覆盖外层归约身份；使用：候选启动前调用一次；边界：首个成功即返回的策略不能共享更优解证明。
func withComparisonScope(ctx context.Context, comparator string, first bool) context.Context {
	if first {
		comparator = ""
	}
	return context.WithValue(ctx, comparisonScopeKey{}, &ComparisonScope{comparator: comparator})
}

// ComparisonFor 职责：查询所在候选组使用的比较规则；使用：仅当比较器完全相同时返回身份；边界：未显式指定、同名嵌套和首次成功不会混用。
func ComparisonFor(ctx context.Context, comparator string) *ComparisonScope {
	if ctx == nil || comparator == "" {
		return nil
	}
	s, _ := ctx.Value(comparisonScopeKey{}).(*ComparisonScope)
	if s == nil || s.comparator != comparator {
		return nil
	}
	return s
}
