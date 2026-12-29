package workflow

// 文件职责：校验候选归约范围隔离。使用：嵌套组、不同规则及首次成功。边界：不依赖具体领域参数。

import (
	"context"
	"testing"
)

// TestConveyorComparisonScope 职责：检验同名嵌套与首次成功不会读到外组身份。使用：派生多个子上下文。边界：同一组的普通子步骤仍共享一次归约。
func TestConveyorComparisonScope(t *testing.T) {
	parent := context.Background()
	root := withComparisonScope(parent, "layout", false)
	a := ComparisonFor(root, "layout")
	child, cancel := context.WithCancel(root)
	defer cancel()
	if a == nil || ComparisonFor(child, "layout") != a || ComparisonFor(root, "reserve") != nil || ComparisonFor(nil, "layout") != nil || ComparisonFor(parent, "layout") != nil {
		t.Fatal("候选比较身份错误")
	}
	b := ComparisonFor(withComparisonScope(root, "layout", false), "layout")
	if b == nil || a == b || ComparisonFor(withComparisonScope(root, "layout", true), "layout") != nil || ComparisonFor(withComparisonScope(root, "reserve", false), "layout") != nil {
		t.Fatal("嵌套候选泄漏外层归约身份")
	}
}
