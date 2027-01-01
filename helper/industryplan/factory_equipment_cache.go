package industryplan

// 文件职责：复用同一规划轮在不同星球合同中拷贝的已量化生产块的辅机估算。
// 使用：串行分工和燃料闭环；边界：真实蓝图仍逐块核验，无能力凭证的生产块不缓存。

import (
	"reflect"

	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/quant"
)

type factoryEquipmentKey struct{}

// factoryEquipmentRow 绑定量化生产块身份与施工档位。每份切块独有一份只读的容量凭证，迁星只复制该凭证。
type factoryEquipmentRow struct {
	data           *quant.Dataset
	capacity       *quant.ProductionCapacity
	belt, inserter int
}

type factoryAccessories struct{ arms, coaters int }

// factoryEquipmentShape 分桶同配方、机型、台数与精确负荷的量化行。完整内容仍须相等才能复用辅机判断。
type factoryEquipmentShape struct {
	data                   *quant.Dataset
	recipe, machine, count int
	exact                  float64
	belt, inserter         int
}

type factoryEquipmentEntry struct {
	row   quant.Production
	value factoryAccessories
}

type factoryEquipmentCache struct {
	references  map[factoryEquipmentRow]factoryAccessories
	shapes      map[factoryEquipmentShape][]factoryEquipmentEntry
	cardinality int
}

func newFactoryEquipmentCache() *factoryEquipmentCache {
	return &factoryEquipmentCache{references: make(map[factoryEquipmentRow]factoryAccessories), shapes: make(map[factoryEquipmentShape][]factoryEquipmentEntry)}
}

// accessories 保留原辅机计数，不改变任何分工。调用方传入的块在迁星后仍是量化器的只读副本。
func (c *factoryEquipmentCache) accessories(data *quant.Dataset, rows []quant.Production, belt, inserter int) (arms, coaters int) {
	if c == nil {
		return buildcore.EstimateFactoryAccessories(data, rows, belt, inserter)
	}
	for i := range rows {
		row := &rows[i]
		key := factoryEquipmentRow{data, row.Capacity, belt, inserter}
		value, ok := c.references[key]
		if !ok {
			if row.Capacity != nil {
				value = c.findShape(data, row, belt, inserter)
				if len(c.references) >= 1<<15 {
					clear(c.references)
				}
				c.references[key] = value
			} else {
				value.arms, value.coaters = buildcore.EstimateFactoryAccessories(data, rows[i:i+1], belt, inserter)
			}
		}
		arms += value.arms
		coaters += value.coaters
	}
	return arms, coaters
}

// findShape 复用值完全相同但容量指针不同的燃料重算与分工切块；不以近似浮点数跨越设备能力边界。
func (c *factoryEquipmentCache) findShape(data *quant.Dataset, row *quant.Production, belt, inserter int) factoryAccessories {
	key := factoryEquipmentShape{data, row.RecipeID, row.MachineID, row.MachineCount, row.ExactMachineCount, belt, inserter}
	for _, prior := range c.shapes[key] {
		// 解析、喷涂、净流和毛流全部一致时才复用，不假定单机比例可近似折算。
		if reflect.DeepEqual(prior.row, *row) {
			return prior.value
		}
	}
	var value factoryAccessories
	value.arms, value.coaters = buildcore.EstimateFactoryAccessories(data, []quant.Production{*row}, belt, inserter)
	if c.cardinality >= 1<<15 {
		clear(c.shapes)
		c.cardinality = 0
	}
	c.shapes[key] = append(c.shapes[key], factoryEquipmentEntry{*row, value})
	c.cardinality++
	return value
}
