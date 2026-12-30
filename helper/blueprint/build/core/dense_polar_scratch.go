package build

// 文件职责：为球面装箱的重投影和旋转提供单次调用内的工作区。
// 使用：每次更换试探纬度时重用存储。边界：只借用空切片，原生坐标和逐个探针仍按当前刚体重新计算。

// polarPackingScratch 职责：把当前纬度的投影和旋转存放在不同数组中。
// 使用：经向紧凑搜索保留最佳纬度时交换两套工作区。边界：不能借用初始单元或已经加入全场索引的数组。
type polarPackingScratch struct {
	projected, rotated polarUnitOccupancy
}

// reusePolarProjection 职责：从上个纬度借用可变长数组。
// 使用：重投影前构建空结果。边界：边界值、校验标志与独立求解的臂盒不可沿用，选择体积需逐盒重新标记。
func reusePolarProjection(old polarUnitOccupancy) polarUnitOccupancy {
	clear(old.selections)
	return polarUnitOccupancy{
		boxes: old.boxes[:0], nodes: old.nodes[:0], selections: old.selections,
		belts: old.belts[:0], selectionBelts: old.selectionBelts[:0], arms: old.arms[:0], stations: old.stations[:0],
	}
}

// resizePolarBuffer 职责：按本次实际对象数调整覆盖写入的缓冲区。
// 使用：固定长度的旋转和快照。边界：不清空旧值，只有完整覆盖后才能读取。
func resizePolarBuffer[T any](buffer []T, n int) []T {
	if cap(buffer) < n {
		return make([]T, n)
	}
	return buffer[:n]
}

// prepareRotation 职责：为各维度的旋转探针准备同长度缓冲区。
// 使用：在经向搜索前调用一次。边界：早退的冲突位置留下的内容不可提交，仍须完成全部原有检查。
func (m *polarPackingScratch) prepareRotation(part *polarUnitOccupancy) {
	r := &m.rotated
	r.boxes = resizePolarBuffer(r.boxes, len(part.boxes))
	r.nodes = resizePolarBuffer(r.nodes, len(part.nodes))
	r.belts = resizePolarBuffer(r.belts, len(part.belts))
	r.selectionBelts = resizePolarBuffer(r.selectionBelts, len(part.selectionBelts))
	r.arms = resizePolarBuffer(r.arms, len(part.arms))
	r.armBoxes = resizePolarBuffer(r.armBoxes, len(part.armBoxes))
}

// polarPlacedSnapshot 职责：以指针和值配对保存最佳纬度的实体快照。
// 使用：找到更窄的摆放后完整覆盖。边界：下一次试位会原地变换所有实体，不能只保留单元指针。
type polarPlacedSnapshot struct {
	target *placed
	value  placed
}
