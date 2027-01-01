package industryworkspace

// 文件职责：从已解码的施工分图单独定位行星收货站，只作为本地中转末端。
// 使用：准备分图时投影，分配实收后核对。边界：不进入星际塔、航线、站组、船队或星际塔充电清单。

import (
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/transport"
)

// readLocalReceivers 职责：保留分图编号、实际坐标和独立制造收货槽。
// 使用：只读取有行星塔的分图，沿用星际塔的原点和接缝规则。
// 边界：没有有效首槽的站仍占用该坐标，不能被另一张图的同址塔冒领。原带路及动态容量由 VerifyReceivers 另验。
func readLocalReceivers(ctx context.Context, site *PlanetSheet, sheet int, doc blueprint.Document) ([]freightTower, error) {
	var records []blueprint.Building
	for _, b := range doc.Buildings {
		if b.ItemID == 2103 {
			records = append(records, b)
		}
	}
	if len(records) == 0 {
		return nil, nil
	}
	limit, err := transport.StationItemCapacity(2103)
	if err != nil {
		return nil, err
	}
	doc.Buildings, doc.Reform = records, nil
	anchor := planet.Position{Longitude: site.Longitude * math.Pi / 180, Latitude: site.Latitude * math.Pi / 180}
	objects, err := planet.ProjectDocument(ctx, doc, anchor, "本地收货末端")
	if err != nil {
		return nil, fmt.Errorf("星球 %d 第 %d 张图的行星站投影失败：%w", site.ID, sheet, err)
	}
	rows := make([]freightTower, len(objects))
	for i, o := range objects {
		b := o.Building
		t := &rows[i]
		t.id, t.sheet, t.index = site.ID, sheet, b.Index
		t.lon, t.lat = math.Remainder(o.First.Longitude*180/math.Pi, 360), o.First.Latitude*180/math.Pi
		p := b.Parameters
		if b.ModelIndex != 49 || b.Index < 0 || o.First.Height != 0 || len(p) != 2048 || p[0] <= 0 || p[1] != 2 || p[2] != 0 || p[3] <= 0 || int(p[3]) > limit ||
			p[320] != 200000 || p[321] != -100000000 || p[326] != 10 || p[330] != 0 || p[331] != 0 || p[332] != 0 || p[333] != 0 || p[334] != 0 ||
			slices.ContainsFunc(p[4:30], func(x int32) bool { return x != 0 }) {
			continue
		}
		t.droneMinimum, t.droneAuto = p[326], p[330]
		t.slots[0] = freightSlot{number: 1, item: int(p[0]), local: int(p[1]), remote: int(p[2]), capacity: int(p[3])}
	}
	return rows, nil
}

// locateIntake 职责：只向本地末端开放独立的行星站索引。使用：按经纬度复位，拒绝跨图及跨型号重位。
// 边界：中转供塔只能用原星际塔索引，货运和充电调用的 locate 不会选中行星站。
func (m *freightManifest) locateIntake(id int64, e planet.IntakeEnd, allowLocal bool) (*freightTower, bool, error) {
	var local *freightTower
	for i := range m.localEnds[id] {
		t := &m.localEnds[id][i]
		if !t.atIntake(e.Longitude, e.Latitude) {
			continue
		}
		if !allowLocal || local != nil {
			return nil, false, fmt.Errorf("星球 %d 的行星收货站位置重复或被用作中转供塔", id)
		}
		local = t
	}
	if local == nil {
		v, err := m.locate(id, e.Longitude, e.Latitude)
		return v, false, err
	}
	for _, v := range m.towers[id] {
		if v.atIntake(e.Longitude, e.Latitude) {
			return nil, false, fmt.Errorf("星球 %d 的星际塔和行星收货站坐标重复", id)
		}
	}
	return local, true, nil
}

// checkLocalReceiverSupply 职责：逐槽核对唯一的发货方和来自实装航线的整组实收。
// 使用：仅有行星收货末端的组。边界：其他本供、无派机或虚假槽位不能冒充实收不足来触发改派。
func (m *freightManifest) checkLocalReceiverSupply(hub *freightSlot, t planet.IntakeTransfer, received float64) error {
	id := hub.tower.id
	if !hub.relay || t.Hub.Drones <= 0 || !(t.Hub.Rate >= 0) || math.IsInf(t.Hub.Rate, 0) {
		return fmt.Errorf("星球 %d 的物品 %d 缺少独立行星末端的中转派机凭证", id, t.ItemID)
	}
	for _, v := range m.towers[id] {
		for j := range v.slots {
			s := &v.slots[j]
			if s != hub && s.item == t.ItemID && s.local == 1 {
				return fmt.Errorf("星球 %d 的物品 %d 存在其它本供槽，无法核对行星末端的唯一供塔", id, t.ItemID)
			}
		}
	}
	need := t.Hub.Rate
	for _, d := range t.Ends {
		need += d.Rate
	}
	if !(need > 0) || math.IsInf(need, 0) || math.IsInf(received, 0) || math.IsNaN(received) {
		return fmt.Errorf("星球 %d 的物品 %d 中转实收或需求无效", id, t.ItemID)
	}
	if received < need && !freightEqual(received, need) {
		return &intakeReceiptError{site: id, item: t.ItemID}
	}
	return nil
}
