package industryplan

// 文件职责：共用原版燃料模块的确定性辅机负荷。边界：地形拆组、额外配送及布局仍按实物检查。

import (
	"math"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/transport"
)

// FuelFeedMaxGenerators 是一条燃料带可接的机组数上限；带速及施工空间可限制实际组数。
const FuelFeedMaxGenerators = 8

// FuelFeedBatchLimit 根据燃料消费和模块固定的一级带计算一组的最大机组数。
func FuelFeedBatchLimit(perPlant float64) int {
	belt, err := transport.BeltCapacityPerMinute(1)
	if err != nil || !finite(perPlant) || perPlant <= 0 {
		return 0
	}
	return int(min(FuelFeedMaxGenerators, math.Floor((belt+1e-6)/perPlant)))
}

// FuelFeedSorterLevel 沿用旧施工合同的默认三级爪。
func FuelFeedSorterLevel(level int) int {
	if level == 0 {
		return 3
	}
	return level
}

// FuelFeedMinimum 计算每台一爪的确定负荷与至少需要的专属燃料塔，不推测场地是否须拆成更多组。
func FuelFeedMinimum(catalog *facts.Catalog, plants int, perPlant float64, inserter int) (float64, int) {
	limit := FuelFeedBatchLimit(perPlant)
	if plants <= 0 || limit <= 0 {
		return 0, 0
	}
	return fuelFeedArmMW(catalog, inserter) * float64(plants), 1 + (plants-1)/limit
}

func fuelFeedArmMW(catalog *facts.Catalog, inserter int) float64 {
	arm, _ := catalog.Lookup(2010 + FuelFeedSorterLevel(inserter))
	if arm.Power == nil {
		return 0
	}
	return float64(arm.Power.Work) * .00006
}

func fuelFeedTowerMW(catalog *facts.Catalog) float64 {
	tower, _ := catalog.Lookup(2104)
	if tower.Power == nil {
		return 0
	}
	return float64(tower.Power.Idle) * .00006
}

// plannedFuelFeedMW 返回选定燃料机组按实体台数另行计入合同的分拣器与塔待机负荷。
func plannedFuelFeedMW(catalog *facts.Catalog, source PowerSource, level int) float64 {
	if level <= 0 || source.FuelItemID == 0 || source.Count <= 0 ||
		source.FacilityID != 2204 && source.FacilityID != 2210 && source.FacilityID != 2211 {
		return 0
	}
	arms, towers := FuelFeedMinimum(catalog, source.Count, source.FuelRatePerMinute/float64(source.Count), level)
	return arms + float64(towers)*fuelFeedTowerMW(catalog)
}

// fuelPlantCount 从电厂额定发电量扣除一爪及组数对应的燃料塔，再求满足自身负荷的最少台数。
func fuelPlantCount(catalog *facts.Catalog, load, rating, perPlant float64, inserter, initial int) int {
	limit := FuelFeedBatchLimit(perPlant)
	net := rating - fuelFeedArmMW(catalog, inserter)
	if limit <= 0 || net <= 0 || !finite(net) || initial <= 0 {
		return initial
	}
	towerMW := fuelFeedTowerMW(catalog)
	for count := initial; ; {
		towers := 1 + (count-1)/limit
		want := math.Ceil((load + float64(towers)*towerMW) / net)
		if want <= float64(count) || !finite(want) || want >= float64(math.MaxInt) {
			return count
		}
		count = int(want)
	}
}
