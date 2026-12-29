package store

// 文件职责：读取、保存和切换游戏助手长期目标。
// 使用：游戏助手服务持锁提交目标快照；边界：所有选择和写入按玩家归属隔离且使用现有数据库连接。

import (
	"errors"
	"fmt"

	agentModel "DysonSphereBox/model/agent"
	"gorm.io/gorm"
)

// LoadActiveGameGoal 职责：查找玩家当前目标；使用：应用启动后首次读取；边界：无活动目标时返回 nil。
func LoadActiveGameGoal(owner string) (*agentModel.GameGoal, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	var goal agentModel.GameGoal
	err = db.Where("owner = ? AND active = ?", owner, true).Order("updated_at DESC").First(&goal).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &goal, nil
}

// SaveGameGoal 职责：原子保存完整目标及状态；使用：每次规划提交、委派状态和终态更新；边界：新目标将该玩家其他目标归档，拒绝跨用户覆盖。
func SaveGameGoal(goal agentModel.GameGoal) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var existing agentModel.GameGoal
		err := tx.Where("id = ?", goal.ID).First(&existing).Error
		if err == nil && existing.Owner != goal.Owner {
			return errors.New("目标归属不匹配")
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if goal.Active {
			if err := tx.Model(&agentModel.GameGoal{}).Where("owner = ? AND id <> ? AND active = ?", goal.Owner, goal.ID, true).Update("active", false).Error; err != nil {
				return err
			}
		}
		return tx.Save(&goal).Error
	})
}

// ArchiveGameGoal 职责：结束当前目标选择；使用：新建目标；边界：保留历史和计划，按用户限制更新。
func ArchiveGameGoal(owner, id string) error {
	if id == "" {
		return nil
	}
	db, err := requireDB()
	if err != nil {
		return err
	}
	return db.Model(&agentModel.GameGoal{}).Where("owner = ? AND id = ?", owner, id).Update("active", false).Error
}

// ListGameGoals 职责：返回玩家历史目标摘要；使用：恢复目标列表；边界：不读取大 JSON 字段。
func ListGameGoals(owner string) ([]agentModel.GameGoal, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	var goals []agentModel.GameGoal
	err = db.Select("id, owner, active, objective, status, plan_version, created_at, updated_at").Where("owner = ?", owner).Order("updated_at DESC").Find(&goals).Error
	return goals, err
}

// ActivateGameGoal 职责：原子选择一个已存在的目标；使用：历史恢复；边界：禁止访问其他玩家目标，原活动目标保留。
func ActivateGameGoal(owner, id string) (*agentModel.GameGoal, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	var goal agentModel.GameGoal
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("owner = ? AND id = ?", owner, id).First(&goal).Error; err != nil {
			return fmt.Errorf("目标不存在或无法读取：%w", err)
		}
		if err := tx.Model(&agentModel.GameGoal{}).Where("owner = ? AND active = ?", owner, true).Update("active", false).Error; err != nil {
			return err
		}
		goal.Active = true
		return tx.Model(&agentModel.GameGoal{}).Where("owner = ? AND id = ?", owner, id).Update("active", true).Error
	})
	if err != nil {
		return nil, err
	}
	return &goal, nil
}
