package build

// 文件职责：把局部成品端接到真实可取货箱。只接受固体目标，仍按规范边记实际臂能力。

import (
	"context"
	"math"
)

func (route *transportRoute) isMachineCollection() bool {
	return route.machineEnds[0] != nil && route.to == nil && route.boundary != nil && route.boundary.record.ItemID == 2101
}

// placeMachineDirectCollection 搜索同层实体箱和直达空槽，验证失败时回滚局部建筑。
func (b *builder) placeMachineDirectCollection(ctx context.Context, rows []*transportRow, prototypes []machineDirectPrototype, storage machineDirectPrototype, layout *machineDirectLayout, pending []machineDirectTerminal, ports []machineDirectPort, index int, budget *int) bool {
	t := pending[index]
	row, pose := t.row, layout.poses[t.row]
	packing, packed := ctx.Value(machineDirectPackingKey{}).(machineDirectPacking)
	var existingArms machineDirectTrialBoxes
	for slotIndex, slot := range prototypes[row].slots[pose.yaw] {
		mask := uint16(1) << slotIndex
		dx, dy := int(math.Round(slot.dx)), int(math.Round(slot.dy))
		if layout.used[row]&mask != 0 || absInt(dx)+absInt(dy) != 1 {
			continue
		}
		from := pose.port(slot)
		for distance := 3; distance <= 5; distance++ {
			for _, offset := range []int{0, -1, 1, -2, 2} {
				center := machineDirectPose{x: pose.x + dx*distance - dy*offset, y: pose.y + dy*distance + dx*offset, placed: true}
				if packed {
					if center.x != packing.collection[0] || center.y != packing.collection[1] {
						continue
					}
					center.yaw = packing.collection[2]
				}
				for storageSlot, target := range storage.slots[center.yaw] {
					if target.dx*slot.dx+target.dy*slot.dy > -.92 {
						continue
					}
					to := center.port(target)
					x, y := to.x-from.x, to.y-from.y
					length := math.Hypot(x, y)
					if length < machineDirectMinSlotGap || length > 3.77 || (x*slot.dx+y*slot.dy)/length < .925 {
						continue
					}
					reach := min(3, max(1, int(math.RoundToEven(length-.3))))
					if inserterCapacityPerMinute(b.setting.InserterLv, reach)+1e-6 < t.route.rate {
						continue
					}
					*budget--
					if *budget < 0 || ctx.Err() != nil {
						return false
					}
					begin := len(b.all)
					b.owner = -1
					delta := packing.seams[len(rows)].point()
					store := b.make(2101, float64(center.x)+delta.x, float64(center.y)+delta.y, 0)
					store.record.Yaw, store.record.Yaw2 = float32(center.yaw*90), float32(center.yaw*90)
					if packed {
						store.layoutFootprint = storage.footprint
					}
					store.record.Parameters = make([]int32, 110)
					arm := b.makeMachineDirectArm(rows[row].line.machines[0], store, from, to,
						machineDirectYaw(slot.dx, slot.dy), machineDirectYaw(-target.dx, -target.dy),
						slotIndex, storageSlot, reach, t.route.edge.ItemID)
					records, _, _, err := b.records()
					plane := machineDirectPlane(ctx)
					if err == nil {
						err = plane.validateStaticColliders(ctx, records)
					}
					if err == nil {
						err = existingArms.validate(ctx,plane,records,begin)
					}
					if err == nil {
						err = plane.validateBeltBuildingOccupancy(ctx, records)
					}
					if err == nil {
						layout.used[row] |= mask
						ports[index] = machineDirectPort{arm: arm, tip: store}
						if b.machineDirectPorts(ctx, rows, prototypes, storage, layout, pending, ports, index+1, budget) {
							return true
						}
						layout.used[row] &^= mask
					}
					b.all = b.all[:begin]
				}
			}
		}
	}
	return false
}
