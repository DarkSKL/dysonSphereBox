package planet

// 文件职责：用整星终检已证实的跨工区带机碰撞重选后放工区。只限固定投影与原撞对，报价和最终验收规则不变。

import (
	"context"
	"slices"
	"strings"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
)

// moduleContactPose 保留投影前的绝对端点和原型姿态，不持有整图、模板参数或会重排的连接编号。
type moduleContactPose struct {
	module              string
	first, second       Position
	item, model, recipe int16
	yaw                 float32
}

func contactPose(o *Object) moduleContactPose {
	b := &o.Building
	return moduleContactPose{o.Module, o.First, o.Second, b.ItemID, b.ModelIndex, b.RecipeID, b.Yaw}
}

type moduleBeltContact struct {
	planet                       int64
	machine, belt, before, after moduleContactPose
}

// buildWithModuleBeltContact 只在整星铺地时收集撞对。此时纬带固定为 [-249,249]，主区与经度原点不随其余工区改动。
func buildWithModuleBeltContact(ctx context.Context, req Request) (Result, error) {
	if req.Foundation != "planet" || req.avoidFinalBelt != nil {
		return Build(ctx, req)
	}
	var hit buildcore.PlanetThroughBeltContact
	result, err := Build(buildcore.WithPlanetBeltConflict(ctx, &buildcore.PlanetBeltConflict{Contact: &hit}), req)
	issue, ok := err.(*Error)
	if !ok || !hit.Found || ctx.Err() != nil {
		return result, err
	}
	// assemblePlanet 只重编号，不改变记录顺序。只认两个分别经 attachManufacturing 提交的独立工区。
	machine, belt := &req.Objects[hit.Building], &req.Objects[hit.Belt]
	before, after := &req.Objects[hit.Input], &req.Objects[hit.Output]
	manufacturing := func(module string) bool {
		return strings.HasPrefix(module, "制造模块 ") || strings.HasPrefix(module, "直连制造模块 ")
	}
	if belt.First.Height >= 1 && machine.Module != belt.Module && manufacturing(machine.Module) && manufacturing(belt.Module) &&
		before.Module == belt.Module && after.Module == belt.Module {
		issue.finalBelt = &moduleBeltContact{req.PlanetID, contactPose(machine), contactPose(belt), contactPose(before), contactPose(after)}
	}
	return result, err
}

func (hit *moduleBeltContact) hasMachine(objects []Object) bool {
	return slices.ContainsFunc(objects, func(o Object) bool { return contactPose(&o) == hit.machine })
}

// hasBelt 按原版终检顺序用最后一个带出口反填输入。工区独立编号与提交后全局编号均按实际连接查找。
func (hit *moduleBeltContact) hasBelt(objects []Object) bool {
	for i := range objects {
		if contactPose(&objects[i]) != hit.belt {
			continue
		}
		b := &objects[i].Building
		from := b.InputObjIdx
		for j := range objects {
			peer := &objects[j].Building
			if peer.ItemID >= 2001 && peer.ItemID <= 2003 && peer.OutputObjIdx == b.Index {
				from = peer.Index
			}
		}
		var before, after bool
		for j := range objects {
			o := &objects[j]
			before = before || o.Building.Index == from && contactPose(o) == hit.before
			after = after || o.Building.Index == b.OutputObjIdx && contactPose(o) == hit.after
		}
		return before && after
	}
	return false
}

// avoidAt 只在先放一侧完整重现时检查后放一侧。换带、换机、换姿态或换锚后沿用原候选。
func (hit *moduleBeltContact) avoidAt(req Request, module string) func([]Object) bool {
	if hit == nil || req.PlanetID != hit.planet || req.Foundation != "planet" {
		return nil
	}
	if module == hit.machine.module && hit.hasBelt(req.Objects) {
		return hit.hasMachine
	}
	if module == hit.belt.module && hit.hasMachine(req.Objects) {
		return hit.hasBelt
	}
	return nil
}
