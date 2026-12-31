package saveanalysis

// 文件职责：将旧带真实连接映射到施工快照。使用：读取本星带段池后一次性解析。
// 边界：只承认有效带段与实体的双向映射，不能将预建、缺失或单向记录连成带。

import "slices"

// attachBeltOutputs 职责：检查带段池出口和下游输入，再保存实际出口位置。使用：仅在读档时调用。
// 边界：编号属于带段池，不能用作实体号。缺少任意一端时仍保留原有的节点占位。
func (f *factoryLine) attachBeltOutputs(buildings []PlanetBuilding, links []layoutBeltComponent) {
	for i := range buildings {
		b := &buildings[i]
		if b.Prebuild || b.ID <= 0 || b.ItemID < 2001 || b.ItemID > 2003 {
			continue
		}
		id := f.beltByEntity[b.ID]
		if id > 0 && id < int64(len(links)) && int64(links[id].id) == id && f.belts[id].entity == b.ID {
			links[id].owner = b
		}
	}
	for i := range links {
		src := &links[i]
		if src.owner == nil {
			continue
		}
		out := f.belts[int64(i)].output
		if out <= 0 || out >= int64(len(links)) || out == int64(i) {
			continue
		}
		dst := &links[out]
		if dst.owner != nil && slices.Contains(dst.inputs[:], src.id) {
			src.owner.beltOutput = &dst.owner.Position
		}
	}
}
