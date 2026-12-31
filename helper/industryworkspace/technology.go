package industryworkspace

// 文件职责：将存档科技与模拟参数合并为本单的有效配置。使用：副产试算与正式施工开始前。
// 边界：仅更新请求副本，存档本身和已解锁的科技不变。

import (
	"fmt"
	"math"

	"DysonSphereBox/helper/saveanalysis"
)

// applySnapshotTechnology 职责：同步有效科技和制造配方解锁；使用：预览和正式建线量化前；
// 边界：仅在存档科技模式按已解锁配方生产，模拟科技和旧请求仍保留显式设置。
func applySnapshotTechnology(req *Request, snapshot *saveanalysis.Snapshot) (*saveanalysis.PlanningTechnology, []string, error) {
	tech := snapshot.PlanningTechnology()
	changes, err := applyTechnology(req, tech)
	if err == nil && req.Options.TechnologyMode == "save" {
		req.Planning.Quant = req.Planning.Quant.WithUnlockedRecipes(snapshot.RecipeUnlocked)
	}
	return tech, changes, err
}

// applyTechnology 在求解与实物核验之前统一采矿和船运输入。旧请求保留显式参数，未指定部分使用存档。
func applyTechnology(req *Request, tech *saveanalysis.PlanningTechnology) (changes []string, err error) {
	if tech == nil {
		if req.Options.TechnologyMode == "save" {
			return nil, fmt.Errorf("未能读取此存档的采矿、运输和施工科技")
		}
		return nil, req.Planning.NormalizeVesselCargo()
	}
	saved := req.Options.TechnologyMode == "save"
	p := &req.Planning
	l := &p.Logistics
	if saved || l.SpeedMultiplier == 0 {
		l.SpeedMultiplier = 1
	}
	if saved {
		l.CargoMultiplier = 1
	}
	if saved || l.CargoPerVessel == 0 {
		l.CargoPerVessel = float64(tech.ShipCargo)
	}
	// 先套用科技再校验。施工与备货会直接读取这里的请求，不能只归一化求解器内部副本。
	if err := p.NormalizeVesselCargo(); err != nil {
		return nil, err
	}
	if !saved && p.Mining.SpeedMultiplier == 0 {
		p.Mining.SpeedMultiplier = p.Quant.Settings.MiningSpeedMultiple
	}
	set := func(value *float64, factor, actual float64, label string) {
		if saved || *value == 0 {
			*value = actual
		}
		if effective := *value * factor; math.Abs(effective-actual) > 0.00001 {
			changes = append(changes, fmt.Sprintf("%s，存档 %g，模拟 %g", label, actual, effective))
		}
	}
	set(&p.Mining.SpeedMultiplier, 1, tech.MiningSpeed, "采矿倍率")
	p.Quant.Settings.MiningSpeedMultiple = p.Mining.SpeedMultiplier
	if cargo := l.CargoPerVessel * l.CargoMultiplier; (p.EnableLogistics == nil || *p.EnableLogistics) && cargo != float64(tech.ShipCargo) {
		changes = append(changes, fmt.Sprintf("单船运量，存档 %d，模拟 %g", tech.ShipCargo, cargo))
	}
	set(&l.CruiseSpeed, l.SpeedMultiplier, tech.CruiseSpeed, "运输船巡航速度")
	set(&l.WarpSpeed, l.SpeedMultiplier, tech.WarpSpeed, "运输船曲速")
	if saved || l.WarpEnabled == nil {
		warp := tech.WarpUnlocked
		l.WarpEnabled = &warp
	} else if *l.WarpEnabled != tech.WarpUnlocked {
		changes = append(changes, "曲速航行开关与存档解锁状态不同")
	}
	return changes, nil
}
