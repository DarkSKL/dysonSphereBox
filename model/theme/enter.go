package theme

// 文件职责：登记个人主题、草稿、应用快照与本机资格。使用：主进程迁移。边界：设计器只打开已有库。

// ModelGroup 职责：集中主题模型；使用：根注册表；边界：不读取用户配置。
type ModelGroup struct{}

// RegisterModels 职责：提供本地主题表；使用：AutoMigrate；边界：不建立跨账号关联。
func (*ModelGroup) RegisterModels() []interface{} {
	return []interface{}{&ThemePermit{}, &ThemeWork{}, &ThemeRevision{}, &ThemeDraft{}, &ThemeSelection{}, &ThemeAsset{}}
}
