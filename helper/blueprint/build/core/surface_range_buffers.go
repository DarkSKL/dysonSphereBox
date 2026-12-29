package build

// 文件职责：为同一候选的连续纬度复验复用临时数组，减少每个锚点的重复分配。
// 使用：只由单次校验调用栈持有，各纬度串行复用。边界：不复用上一纬度的坐标、占位、碰撞结论或跨度。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// surfaceRangeBuffers 职责：存放一次范围测量的中间结果。使用：各缓冲在填入新的锚点前覆写或清空。边界：不归入几何快照，不可并发共享。
type surfaceRangeBuffers struct {
	first, second []vector
	// staticBoxes 用于逐纬度重建静态盒，不与分拣器盒共用底层存储。
	staticBoxes []placement.OwnedBox
	boxes       []placement.OwnedBox
	spans       map[int32]int32
	nodes       denseNodeTable
	// templates 职责：复用同型号建造盒原型。使用：各纬度仅按值变形。边界：没有世界位置或可通行结论。
	templates colliderTemplates
}

// surfaceAnchorScan 职责：为同一批只读记录的连续锚点提供独占空间。
// 使用：初始锚点筛选和最终可粘贴范围测量。边界：切换记录或修改带路时必须重新建立，不持有上一锚点的许可。
type surfaceAnchorScan struct {
	// buffers 仅作当前扫描的中间存储，links 是原记录的固定编号与实物连线。
	buffers surfaceRangeBuffers
	links   *surfaceRecordLinks
}

// begin 职责：借用本轮缓冲并恢复上一锚点已解析的同图带路。使用：调用后立即延迟执行恢复函数。边界：嵌套快照与空记录不交换缓存。
func (scan *surfaceAnchorScan) begin(encoding *surfaceEncoding, records []blueprint.Building) (func(), error) {
	if len(records) == 0 || encoding.positionSnapshot != nil {
		return encoding.beginPositionSnapshot(records)
	}
	restore, err := encoding.beginRangePositions(records, &scan.buffers)
	if err != nil {
		return nil, err
	}
	snapshot := encoding.positionSnapshot
	snapshot.links = scan.links
	return func() {
		scan.links = snapshot.links
		restore()
	}, nil
}

// beginRangePositions 职责：重算一次粘贴位置的全部主端点。使用：连续范围内逐个锚点调用，退出时恢复原快照。边界：嵌套读取沿用当前同源快照，不借出父层的缓冲。
func (encoding *surfaceEncoding) beginRangePositions(records []blueprint.Building, reuse *surfaceRangeBuffers) (func(), error) {
	if encoding.positionSnapshot != nil || len(records) == 0 {
		return encoding.beginPositionSnapshot(records)
	}
	first, err := encoding.projectRecordPositions(records, false, reuse.first, nil)
	if err != nil {
		return nil, err
	}
	reuse.first = first
	encoding.positionSnapshot = &surfacePositionSnapshot{firstRecord: &records[0], count: len(records), first: first, buffers: reuse}
	return func() { encoding.positionSnapshot = nil }, nil
}

// rangeBuffers 职责：查找当前记录专属的测量缓冲。使用：共享只读阶段内的临时空间。边界：普通规则与不同记录均返回空。
func (encoding *surfaceEncoding) rangeBuffers(records []blueprint.Building) *surfaceRangeBuffers {
	if encoding != nil && encoding.positionSnapshot.matches(records) {
		return encoding.positionSnapshot.buffers
	}
	return nil
}

// denseNodeEntry 职责：保存位置桶的完整键和最近一条同型号记录。使用：复核两组错位投影。边界：索引加一保存，零为空槽。
type denseNodeEntry struct {
	key   uint64
	index int
}

// denseNodeTable 职责：按通道、三轴位置和模型分组。使用：节点合并硬校验。边界：散列只定位，冲突时继续核对完整键和实际模型。
type denseNodeTable []denseNodeEntry

// reset 职责：清空前一纬度的索引。使用：每条带最多登记两次，填充不超过三分之二。边界：容量取决于已验证的实际带数。
func (t *denseNodeTable) reset(belts int) {
	size := 8
	for size < 3*belts {
		size *= 2
	}
	if cap(*t) < size {
		*t = make(denseNodeTable, size)
		return
	}
	*t = (*t)[:size]
	clear(*t)
}

// replace 职责：登记本条带并返回同桶同型号的上一条记录。使用：每组偏移各一次。边界：异型号不能遮蔽后续同档重合。
func (t denseNodeTable) replace(records []blueprint.Building, key uint64, i int) (int, bool) {
	h := (key ^ key>>31) * 0x9e3779b97f4a7c15
	mask := uint64(len(t) - 1)
	for slot := (h ^ h>>32) & mask; ; slot = (slot + 1) & mask {
		e := &t[slot]
		if e.index == 0 {
			e.key, e.index = key, i+1
			return 0, false
		}
		if e.key == key && records[e.index-1].ModelIndex == records[i].ModelIndex {
			prior := e.index - 1
			e.index = i + 1
			return prior, true
		}
	}
}
