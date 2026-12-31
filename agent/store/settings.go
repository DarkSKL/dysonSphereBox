package store

// 文件职责：批量读取主控权限和事务写入配置。
// 使用：宿主装配与设置保存。边界：权限查询不读取 API Key，不在事务中申请另一条数据库连接。

import (
	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/core"
	model "DysonSphereBox/model/system"
	"gorm.io/gorm"
)

// Permissions 职责：在一次查询中捕获授权配置；使用：重建内存策略；边界：不读取令牌或模型连接。
func Permissions() (map[string]string, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	var rows []model.Config
	if err = db.Where("`group` = ? AND (`key` LIKE ? OR `key` IN ?)", a.ConfigGroup, "Allow%", []string{a.ConfigKeyGamePermissionStage, a.ConfigKeyHarnessPlugins}).Order("id desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	values := make(map[string]string, len(rows))
	for _, row := range rows {
		values[row.Key] = row.Value
	}
	return values, nil
}

// SaveSettings 职责：原子保存主控设置；使用：模型与权限一起切换；边界：任一项失败回滚全部项目。
func SaveSettings(values map[string]string) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for key, value := range values {
			if err := core.InitConfigUnit(a.ConfigGroup, key).SetWithDB(tx, value); err != nil {
				return err
			}
		}
		return nil
	})
}
