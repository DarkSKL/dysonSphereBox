package store

import (
	"errors"
	"time"

	agentModel "DysonSphereBox/model/agent"
)

// CreateGameAction 职责：保存不可变动作意图；使用：专业角色预演完成；边界：唯一编号不覆盖旧动作。
func CreateGameAction(action agentModel.GameAction) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	return db.Create(&action).Error
}

// LoadGameAction 职责：读取玩家的单条动作；使用：审批和查回；边界：按可信身份限制。
func LoadGameAction(owner, id string) (agentModel.GameAction, error) {
	var action agentModel.GameAction
	db, err := requireDB()
	if err != nil {
		return action, err
	}
	err = db.Where("owner = ? AND id = ?", owner, id).First(&action).Error
	return action, err
}

// ListGameActions 职责：读取目标动作和其他目标的未决操作；使用：控制台；边界：限定归属，不遗漏需恢复的记录。
func ListGameActions(owner, goal string) ([]agentModel.GameAction, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	var actions []agentModel.GameAction
	err = db.Where("owner = ? AND (goal_id = ? OR status IN ?)", owner, goal, []string{"submitting", "pending", "unverified", "unknown", "partial"}).Order("created_at DESC").Find(&actions).Error
	return actions, err
}

// HasUnresolvedGameAction 职责：查询进档是否有未结动作；使用：资源锁和控制权入口；边界：跨目标与身份阻止重复副作用。
func HasUnresolvedGameAction(session string) (bool, error) {
	db, err := requireDB()
	if err != nil {
		return false, err
	}
	var count int64
	err = db.Model(&agentModel.GameAction{}).Where("session_id = ? AND status IN ?", session, []string{"submitting", "pending", "unverified", "unknown", "partial"}).Count(&count).Error
	return count > 0, err
}

// TransitionGameAction 职责：按原状态原子更新动作回执；使用：提交与恢复；边界：并发或重复结算不能覆盖其他状态。
func TransitionGameAction(action agentModel.GameAction, previous string) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	result := db.Model(&agentModel.GameAction{}).Where("id = ? AND owner = ? AND status = ?", action.ID, action.Owner, previous).Updates(map[string]any{"status": action.Status, "receipt": action.Receipt, "message": action.Message, "updated_at": time.Now().UnixMilli()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("动作状态已变化")
	}
	return nil
}
