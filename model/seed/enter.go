package seed

// 文件职责：注册地图种子模型。使用：启动自动迁移。边界：无数据库操作。

// ModelGroup 职责：聚合种子档案模型。使用：由根模型组引用。边界：不保存运行时状态。
type ModelGroup struct{}

// RegisterModels 职责：返回模型指针。使用：供自动迁移使用。边界：不启动扫描。
func (ModelGroup) RegisterModels() []interface{} {
	return []interface{}{&Profile{}, &Hit{}, &SeedList{}}
}
