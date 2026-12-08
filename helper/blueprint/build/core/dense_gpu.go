package build

// 文件职责：批量筛查普通制造区的整数平移，设备只提议一对碰撞实体。
// 边界：原始双精度规则核实每次剔除，剩余候选沿用完整空间索引和评分次序。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint/build/layoutgpu"
)

// packingGPUWarmupCandidates 在评分实际留下足够候选后再派发，避免为已被面积或路线评分排除的整片格网同步读回。
// 使用：仅普通制造轮廓的单个朝向；边界：率先经过的格点使用原 CPU 窄相位，设备结果仍逐对校验。
const packingGPUWarmupCandidates = 128

type witnessShapes struct {
	bounds  []layoutgpu.Bounds
	indices []int
}

func packingWitnessShapes(shapes []packingShape, x, y float64) witnessShapes {
	var list witnessShapes
	for i := range shapes {
		shape := &shapes[i]
		var kind float32
		switch shape.kind {
		case "static":
		case "inserter":
			kind = 1
		case "port":
			kind = 2
		case "belt":
			kind = 3
		default:
			continue
		}
		list.bounds = append(list.bounds, layoutgpu.Bounds{
			Low:  [4]float32{float32(shape.low[0]/planarGridLength - x), float32(shape.low[1]), float32(shape.low[2]/planarGridLength - y), kind},
			High: [4]float32{float32(shape.high[0]/planarGridLength - x), float32(shape.high[1]), float32(shape.high[2]/planarGridLength - y)},
		})
		list.indices = append(list.indices, i)
		// 只需为失败格点给出一个证据，按当前登记顺序限制单批传输和驱动工作量。
		if len(list.indices) == layoutgpu.MaxShapes {
			break
		}
	}
	return list
}

type packingWitnesses struct {
	cells         []uint32
	width         int
	moving, fixed []int
}

func (p *packingIndex) gpuWitnesses(ctx context.Context, session *layoutgpu.Session, contour packingContour, low vector, width, height int) packingWitnesses {
	if session == nil || p.dense || !p.ready || width <= 0 || height <= 0 || width > layoutgpu.MaxCells/height || width*height < 128 {
		return packingWitnesses{}
	}
	moving := packingWitnessShapes(contour.shapes, math.Floor(low.x), math.Floor(low.y))
	fixed := packingWitnessShapes(p.shapes, 0, 0)
	if len(moving.indices) == 0 || len(fixed.indices) == 0 {
		return packingWitnesses{}
	}
	cells := session.Witnesses(ctx, moving.bounds, fixed.bounds, width, height)
	return packingWitnesses{cells: cells, width: width, moving: moving.indices, fixed: fixed.indices}
}

func (w *packingWitnesses) conflicts(x, y int, dx, dy float64, moving, fixed []packingShape) bool {
	if len(w.cells) == 0 {
		return false
	}
	value := w.cells[y*w.width+x]
	if value == 0 {
		return false
	}
	pair := int(^value)
	if pair >= len(w.moving)*len(w.fixed) {
		return false
	}
	a := shiftPackingShape(moving[w.moving[pair/len(w.fixed)]], dx, dy)
	return packingShapesConflict(&a, &fixed[w.fixed[pair%len(w.fixed)]])
}
