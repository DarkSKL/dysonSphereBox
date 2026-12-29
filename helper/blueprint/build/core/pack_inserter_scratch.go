package build

// 文件职责：在单个装箱轮廓内完成独立编号、端点投影和运动盒测量。
// 使用：大量生产行重复测形时仅复用内存。边界：不保存上个轮廓的指针或检查结论，正式蓝图不从池中取出记录。

import (
	"DysonSphereBox/helper/blueprint"
	"context"
	"sync"
)

// contourMeasurement 职责：保存局部实体编号所需的独占存储。使用：编号后仅用于本轮分拣器测量。边界：清理所有可变引用后才可再次借出。
type contourMeasurement struct {
	// records 职责：按局部顺序记录当前轮廓。使用：精确端点校验。边界：不能随返回的轮廓逃逸。
	records []blueprint.Building
	// indices 职责：核对局部有向引用。使用：只在编号步骤读写。边界：原始实体在本次测量后解除绑定。
	indices map[*placed]int
	// world 职责：保存两端的米制位置与运动盒。使用：进入测量时全部重算。边界：不跨轮廓保留原型表或表面快照。
	world surfaceRangeBuffers
}

// contourMeasurements 职责：提供相互隔离的临时缓冲。使用：轮廓装箱，每次借还只服务一组实体。边界：大块内存不归还。
var contourMeasurements sync.Pool

// measureContour 职责：准备长度匹配的编号区和空指针表。使用：取得临时资源后立即登记释放。边界：允许零实体轮廓。
func measureContour(count int) *contourMeasurement {
	t, _ := contourMeasurements.Get().(*contourMeasurement)
	if t == nil {
		t = &contourMeasurement{indices: make(map[*placed]int, count)}
	}
	if cap(t.records) < count {
		t.records = make([]blueprint.Building, count)
	} else {
		t.records = t.records[:count]
	}
	return t
}

// release 职责：归还局部测量临时内存。使用：无论号码校验、投影和运动盒计算成功或失败都执行。边界：不复用超过 4096 件的缓冲。
func (t *contourMeasurement) release() {
	if cap(t.records) > 4096 {
		return
	}
	clear(t.records)
	clear(t.indices)
	clear(t.world.boxes)
	clear(t.world.templates)
	contourMeasurements.Put(t)
}

// addContourInserters 职责：执行原有局部编号和运动盒校验。使用：只将形状值复制到轮廓中。边界：回收前解除临时投影，不能更改正式实体。
func (out *packingContour) addContourInserters(ctx context.Context, encoding *surfaceEncoding, block []*placed) error {
	t := measureContour(len(block))
	defer t.release()
	local := builder{all: block}
	records, _, err := local.numberedRecordsInto(t.records, t.indices)
	if err != nil {
		return err
	}
	closePositions, err := encoding.beginRangePositions(records, &t.world)
	if err != nil {
		return err
	}
	defer closePositions()
	boxes, err := encoding.surfaceInserterBoxes(ctx, records)
	if err != nil {
		return err
	}
	for _, box := range boxes {
		out.shapes = append(out.shapes, boxPackingShape("inserter", box.Geometry))
	}
	return nil
}
