package build

// 文件职责：在同一只读世界坐标快照内复用建筑编号和游戏预览的带输入。
// 使用：同批粘贴的合并、建筑占用、分流器和带距核验；边界：原始编码和预览回填分离，不跨候选或可变阶段。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/internal/recordindex"
)

// surfaceRecordLinks 职责：记录真实编号和预览输入；使用：按记录位置访问输入；边界：不覆盖原始槽位及单向连接。
type surfaceRecordLinks struct {
	// Index 保存原始编号到位置的映射。
	recordindex.Index
	// incoming 依照游戏预览的记录顺序回填，上游为非带时保留原始输入。
	incoming []int32
	// belts 为本批带节点数，用于预分配碰撞桶。
	belts int
}

// recordLinks 职责：按记录顺序用带输出重建预览输入；使用：只读快照内按需构建一次；边界：非带目标不回填，合流取最后写入者。
func (encoding *surfaceEncoding) recordLinks(records []blueprint.Building) *surfaceRecordLinks {
	snapshot := encoding.positionSnapshot
	if snapshot.matches(records) && snapshot.links != nil {
		return snapshot.links
	}
	links := &surfaceRecordLinks{incoming: make([]int32, len(records))}
	for i := range records {
		record := &records[i]
		links.Add(record.Index)
		links.incoming[i] = record.InputObjIdx
	}
	for i := range records {
		record := &records[i]
		if !surfaceIsBelt(record.ItemID) {
			continue
		}
		links.belts++
		if target, ok := links.Lookup(record.OutputObjIdx); ok && surfaceIsBelt(records[target].ItemID) {
			links.incoming[target] = record.Index
		}
	}
	if snapshot.matches(records) {
		snapshot.links = links
	}
	return links
}

// generationCancelled 职责：检查已取得的请求取消通道；使用：高频逐实体检查；边界：每次迭代均响应取消，空通道表示无取消信号。
func generationCancelled(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}
