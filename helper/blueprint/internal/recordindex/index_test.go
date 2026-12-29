package recordindex

// 文件职责：用逐条写入的普通映射作对照；边界：不假设蓝图来自本地生成器。

import "testing"

// TestIndexMatchesMap 覆盖连续前缀、乱序、重复、稀疏和缺失编号。
func TestIndexMatchesMap(t *testing.T) {
	for _, ids := range [][]int32{{0, 1, 2, 3}, {0, 1, 0, 3}, {0, 5, 2, 1}, {1000000, -1, 8, 8}} {
		var idx Index
		want := make(map[int32]int)
		for i, id := range ids {
			_, duplicate := want[id]
			if idx.Add(id) != duplicate {
				t.Fatalf("编号 %d 的重复状态不匹配", id)
			}
			want[id] = i
			for _, probe := range []int32{-1, 0, 1, 2, 3, 4, 5, 8, 1000000} {
				got, ok := idx.Lookup(probe)
				if pos, exists := want[probe]; got != pos || ok != exists {
					t.Fatalf("登记 %v 后查询 %d 得到 %d, %v，期望 %d, %v", ids[:i+1], probe, got, ok, pos, exists)
				}
			}
		}
	}
}
