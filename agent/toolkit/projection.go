package toolkit

// 文件职责：提供可复用的按数量与编码体积裁剪工具。使用：组装模型可读的摘要。边界：不改变原始业务响应和条目顺序。

import "encoding/json"

// ClipSlice 职责：只映射限定数量的前缀。使用：列表或嵌套明细。边界：空结果返回空数组，非正上限不访问元素。
func ClipSlice[T, R any](items []T, limit int, mapFn func(T) R) ([]R, bool) {
	n := min(len(items), max(limit, 0))
	out := make([]R, n)
	for i := range n {
		out[i] = mapFn(items[i])
	}
	return out, n < len(items)
}

// BudgetItems 职责：按各条目 JSON 字节数累加预算。使用：预留分页外壳与分隔符开销后追加摘要。边界：遇到编码错误或超限立即截断，不跳项。
func BudgetItems[T any](items []T, budgetBytes, overhead int, mapFn func(T) map[string]any) ([]map[string]any, bool) {
	out := make([]map[string]any, 0, min(len(items), 64))
	left := max(0, budgetBytes) - max(0, overhead)
	for _, item := range items {
		if left <= 0 {
			return out, true
		}
		entry := mapFn(item)
		encoded, err := json.Marshal(entry)
		if err != nil || len(encoded) > left {
			return out, true
		}
		left -= len(encoded)
		out = append(out, entry)
	}
	return out, false
}
