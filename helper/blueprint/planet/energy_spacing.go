package planet

// 文件职责：按 16 米体素查找同类风机或地热站。使用：单次能源施工逐台增加占用。
// 边界：使用原世界坐标和严格距离判断，保留同类机组的原版间距。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/industryplan"
)

type energyCenter struct {
	x, y, z float64
}

type energySpacing struct {
	minimum float64
	cells   map[[3]int][]energyCenter
}

// newEnergySpacing 只登记本次施工有专用间距的同类设施，实体、带路和地形继续由原碰撞检查负责。
func newEnergySpacing(req *Request, input ProductionRequest, facility int) *energySpacing {
	var minimum float64
	switch facility {
	case 2203:
		minimum = industryplan.WindTurbineSpacing
	case 2213:
		minimum = industryplan.GeothermalPlantSpacing
	default:
		return nil
	}
	index := &energySpacing{minimum: minimum, cells: make(map[[3]int][]energyCenter)}
	for _, object := range req.Objects {
		if object.Building.ItemID == int16(facility) {
			center, _ := world(object.First)
			index.add(energyCenter{float64(center.X), float64(center.Y), float64(center.Z)})
		}
	}
	for _, object := range input.Resources.Buildings {
		if object.ItemID == int64(facility) {
			p := object.Position
			index.add(energyCenter{p.X, p.Y, p.Z})
		}
	}
	return index
}

// add 将机组登记到间距范围触及的各格，候选点只需查自己的体素。
func (index *energySpacing) add(p energyCenter) {
	r := index.minimum
	for x := obstacleCell(p.x - r); x <= obstacleCell(p.x+r); x++ {
		for y := obstacleCell(p.y - r); y <= obstacleCell(p.y+r); y++ {
			for z := obstacleCell(p.z - r); z <= obstacleCell(p.z+r); z++ {
				key := [3]int{x, y, z}
				index.cells[key] = append(index.cells[key], p)
			}
		}
	}
}

// accept 在普通碰撞与地形检查通过后，检查同类机组的专用间距并登记最终落点。
func (index *energySpacing) accept(p geometry.WorldPoint) bool {
	x, y, z := float64(p.X), float64(p.Y), float64(p.Z)
	for _, prior := range index.cells[[3]int{obstacleCell(x), obstacleCell(y), obstacleCell(z)}] {
		dx, dy, dz := x-prior.x, y-prior.y, z-prior.z
		if math.Hypot(math.Hypot(dx, dy), dz) < index.minimum {
			return false
		}
	}
	index.add(energyCenter{x, y, z})
	return true
}
