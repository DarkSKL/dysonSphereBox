package build

// 文件职责：在同一空间桶按碰撞类别筛选密铺对象。
// 使用：候选私有索引；边界：保留原窄相位，未知类别仍作保守检查。

import "math/bits"

const (
	denseStatic = iota
	denseSplitter
	denseInserter
	denseBelt
	densePort
	densePower
	denseNode
	denseMonitor
	denseMonitorArm
	denseStorageRoof
	denseUnknown
	denseKindCount
)

type densePackingCell struct {
	kinds  uint16
	groups [denseKindCount][]int
}

// denseShapeKind 职责：归一内部碰撞类别；使用：桶内分组和查询；边界：未识别的类别单独保留。
func denseShapeKind(kind string) int {
	switch kind {
	case "static":
		return denseStatic
	case "splitter-selection":
		return denseSplitter
	case "inserter":
		return denseInserter
	case "belt":
		return denseBelt
	case "port":
		return densePort
	case "power":
		return densePower
	case "dense-node":
		return denseNode
	case "dense-monitor":
		return denseMonitor
	case "dense-monitor-arm":
		return denseMonitorArm
	case "storage-roof":
		return denseStorageRoof
	default:
		return denseUnknown
	}
}

// denseQueryKinds 职责：筛选原规则可能冲突的分类；使用：查桶后直接访问所需分组；边界：未知查询遍历所有已登记类别。
func denseQueryKinds(kind int) uint16 {
	const static = 1<<denseStatic | 1<<denseSplitter | 1<<denseBelt | 1<<densePort | 1<<denseUnknown
	switch kind {
	case denseMonitor:
		return 1 << denseMonitorArm
	case denseMonitorArm:
		return 1 << denseMonitor
	case denseNode:
		return 1<<denseNode | 1<<denseStorageRoof
	case denseStorageRoof:
		return 1<<denseNode | 1<<denseBelt
	case densePower:
		return 1<<densePower | 1<<denseUnknown
	case denseStatic:
		return static
	case denseSplitter, densePort:
		return static | 1<<denseInserter
	case denseInserter:
		return 1<<denseInserter | 1<<denseSplitter | 1<<densePort | 1<<denseUnknown
	case denseBelt:
		return (static &^ (1 << denseBelt)) | 1<<denseStorageRoof
	default:
		return 1<<denseKindCount - 1
	}
}

// addDenseShape 职责：追加已接受形状的类别桶；使用：密铺轮廓登记；边界：每个形状在单个桶内只登记一次。
func (packing *packingIndex) addDenseShape(shape *packingShape, id int) {
	if packing.denseCells == nil {
		packing.denseCells = make(map[[3]int]*densePackingCell)
	}
	kind := denseShapeKind(shape.kind)
	worldSpatialBounds(shape.low, shape.high, 4).each(func(cell [3]int) bool {
		bucket := packing.denseCells[cell]
		if bucket == nil {
			bucket = new(densePackingCell)
			packing.denseCells[cell] = bucket
		}
		bucket.kinds |= 1 << kind
		bucket.groups[kind] = append(bucket.groups[kind], id)
		return true
	})
}

// denseShapeFits 职责：一次查询每个空间桶，再按类别执行原相交判断；使用：密铺候选试摆；边界：查询代次仍逐形状重置。
func (packing *packingIndex) denseShapeFits(shape *packingShape) bool {
	kinds := denseQueryKinds(denseShapeKind(shape.kind))
	cells := worldSpatialBounds(shape.low, shape.high, 4)
	for x := cells.low[0]; x <= cells.high[0]; x++ {
		for y := cells.low[1]; y <= cells.high[1]; y++ {
			for z := cells.low[2]; z <= cells.high[2]; z++ {
				bucket := packing.denseCells[[3]int{x, y, z}]
				if bucket == nil {
					continue
				}
				for remaining := kinds & bucket.kinds; remaining != 0; remaining &= remaining - 1 {
					for _, index := range bucket.groups[bits.TrailingZeros16(remaining)] {
						if !packing.query.seen(index) && denseSpatialConflict(shape, &packing.shapes[index]) {
							return false
						}
					}
				}
			}
		}
	}
	return true
}
