package industryworkspace

// 文件职责：把已核验的逐塔站组写入施工分图，供预览和归档共用。
// 边界：分图编号和建筑索引已冻结，施工缓存与分组前的逐塔凭证均保持原样。

import (
	"context"
	"fmt"
	"slices"

	"DysonSphereBox/helper/blueprint"
)

// encodeStationGroups 职责：按实体位置核对原塔并发布全套分图。使用：站组及对应航线通过核验后。
// 边界：只更新最终分图文本。任一原图、回读或取消检查失败，原有文本一字不动。
func (b *Bundle) encodeStationGroups(ctx context.Context, masks map[*freightTower]uint64) error {
	if err := ctx.Err(); err != nil || len(masks) == 0 {
		return err
	}
	m := b.freight
	if m == nil {
		return fmt.Errorf("缺少站组对应的施工塔清单")
	}
	pending := make(map[*freightTower]bool)
	for id, towers := range m.towers {
		for _, tower := range towers {
			if tower == nil || tower.id != id || pending[tower] {
				return fmt.Errorf("星球 %d 的施工塔清单有误", id)
			}
			pending[tower] = true
		}
	}
	for tower, mask := range masks {
		// 原版按带符号的低字恢复组位，两个参数都须落在非负整数范围内。
		if !pending[tower] || int32(mask) < 0 || int32(mask>>32) < 0 {
			return fmt.Errorf("站组引用了清单外的物流塔或无法写入的组位")
		}
	}
	next := make(map[int64]string, len(b.Codes))
	for i := range b.Report.Planets {
		site := &b.Report.Planets[i]
		for j, sheet := range site.Sheets {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, duplicate := next[sheet.ID]; duplicate {
				return fmt.Errorf("施工分图编号 %d 重复", sheet.ID)
			}
			code, err := m.encodeStationGroupSheet(ctx, site, j+1, sheet, b.Codes[sheet.ID], masks, pending)
			if err != nil {
				return fmt.Errorf("星球 %d 第 %d 张图写入站组失败：%w", site.ID, j+1, err)
			}
			next[sheet.ID] = code
		}
	}
	if len(pending) != 0 || len(next) != len(b.Codes) || len(next) != b.Report.BlueprintCount {
		return fmt.Errorf("施工分图或站组清单未逐一对应")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.Codes = next
	return nil
}

// stationGroupSource 核对分图中能读取的实体设置。航线分配后的船时、批次和消纳量仅在清单中保留。
func (t *freightTower) stationGroupSource(row *freightTower, mask uint64) bool {
	if row.sheet != t.sheet || row.index != t.index || row.group != t.group ||
		row.priority != t.priority || row.auto != t.auto || row.charge != t.charge ||
		row.launch != t.launch || row.warp != t.warp || row.mandatory != t.mandatory || row.ports != t.ports {
		return false
	}
	remote := false
	for i, original := range t.slots {
		slot := &row.slots[i]
		if original.number != slot.number || original.item != slot.item || original.local != slot.local ||
			original.remote != slot.remote || original.capacity != slot.capacity {
			return false
		}
		remote = remote || slot.item != 0 && slot.remote != 0
	}
	if !remote {
		return mask == 0
	}
	// 原版在每帧充电量为正时才恢复站组及派船设置。
	return row.charge > 0 && row.group == 0 && row.priority == 4 && row.auto == 0
}

// encodeStationGroupSheet 职责：匹配当前施工张的全部星际塔，只改原版的两个站组参数。
// 边界：分图内编号只用于找到已投影的实体，不能用整星配船表中的旧编号寻址。
func (m *freightManifest) encodeStationGroupSheet(ctx context.Context, site *PlanetSheet, number int, sheet BlueprintSheet,
	code string, masks map[*freightTower]uint64, pending map[*freightTower]bool) (string, error) {
	doc, err := blueprint.Decode(code, true)
	if err != nil {
		return "", err
	}
	if doc.Name != sheet.Name || len(doc.Buildings) != sheet.Buildings {
		return "", fmt.Errorf("施工图标题或建筑数与清单不符")
	}
	rows, err := readFreightTowers(ctx, site, number, doc)
	if err != nil {
		return "", err
	}
	changed := false
	for _, row := range rows {
		tower, err := m.locate(site.ID, row.lon, row.lat)
		if err != nil {
			return "", err
		}
		mask := masks[tower]
		if !pending[tower] || !tower.stationGroupSource(row, mask) || row.index < 0 || int(row.index) >= len(doc.Buildings) {
			return "", fmt.Errorf("星际塔 #%d 的地址、货槽或派船设置与原始清单不符", row.index)
		}
		delete(pending, tower)
		station := &doc.Buildings[row.index]
		if station.Index != row.index || station.ItemID != 2104 {
			return "", fmt.Errorf("星际塔 #%d 的分图内编号无效", row.index)
		}
		if mask != 0 {
			station.Parameters[332], station.Parameters[333] = int32(mask), int32(mask>>32)
			row.group = mask
			changed = true
		}
	}
	if !changed {
		return code, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	doc.OriginalGzip = nil
	encoded, err := blueprint.Encode(doc, doc.EnvelopeVersion)
	if err != nil {
		return "", err
	}
	if !encoded.Verified {
		return "", fmt.Errorf("站组编码未通过蓝图自检")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// 从最终文本独立验证签名和投影，逐塔对比完整参数，包括未改动的本地塔和未知参数位。
	check, err := blueprint.Decode(encoded.Blueprint, true)
	if err != nil {
		return "", err
	}
	if !slices.Equal(doc.EnvelopeFields, check.EnvelopeFields) || len(doc.Buildings) != len(check.Buildings) {
		return "", fmt.Errorf("写入站组后信封或建筑数发生变化")
	}
	back, err := readFreightTowers(ctx, site, number, check)
	if err != nil {
		return "", err
	}
	if len(back) != len(rows) {
		return "", fmt.Errorf("写入站组后星际塔数发生变化")
	}
	for i, want := range rows {
		got := back[i]
		if got.index != want.index || got.lon != want.lon || got.lat != want.lat || got.group != want.group ||
			!slices.Equal(doc.Buildings[want.index].Parameters, check.Buildings[want.index].Parameters) {
			return "", fmt.Errorf("星际塔 #%d 写入站组后回读不符", want.index)
		}
	}
	return encoded.Blueprint, nil
}
