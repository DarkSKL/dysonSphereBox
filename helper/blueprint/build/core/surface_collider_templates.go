package build

// 文件职责：在一次几何检查中复用物品和模型共同确定的原型盒。
// 使用：从目录取得隔离副本，静态、拉伸及采样阶段仅按值读取。边界：不保存变形盒、世界坐标或碰撞结果，不在并发候选间共享。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// colliderTemplates 职责：缓存本轮已核对的建造盒，减少相同机型重复分配。使用：单一原型目录。边界：缺失或不匹配时每次都返回目录错误。
type colliderTemplates map[[2]int16][]placement.Collider

// get 职责：按实体与模型双键取模板。使用：调用方对每个值单独变形。边界：返回值不得写入，不能用同模型替代不同物品的校验。
func (t *colliderTemplates) get(catalog *placement.Catalog, item, model int16) ([]placement.Collider, error) {
	key := [2]int16{item, model}
	if shapes, ok := (*t)[key]; ok {
		return shapes, nil
	}
	shapes, err := catalog.Shapes(item, model)
	if err == nil {
		if *t == nil {
			*t = make(colliderTemplates)
		}
		(*t)[key] = shapes
	}
	return shapes, err
}

// templatesFor 职责：将建造盒复用限制在独立检查或一次纬度复测。使用：只在当前调用栈上访问。边界：没有独占缓冲时不得复用父级快照的可写状态。
func (encoding *surfaceEncoding) templatesFor(records []blueprint.Building) *colliderTemplates {
	if b := encoding.rangeBuffers(records); b != nil {
		return &b.templates
	}
	return new(colliderTemplates)
}
