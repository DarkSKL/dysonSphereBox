package store

// 文件职责：管理 SQLite 扫描档案快照。使用：由桌面服务协调活动任务。边界：所有关联写操作共享事务。

import (
	"DysonSphereBox/core"
	contract "DysonSphereBox/helper/seed/contract"
	model "DysonSphereBox/model/seed"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"time"
)

// database 职责：获取已初始化数据库。使用：所有持久化入口调用。边界：注册阶段不打开连接。
func database() (*gorm.DB, error) {
	if core.GLOBAL.DB == nil {
		return nil, errors.New("本地数据库尚未就绪")
	}
	return core.GLOBAL.DB, nil
}

// Project 职责：转换存储快照。使用：列表和详情复用。边界：不加载独立种子表。
func Project(p model.Profile) (contract.ProfileDTO, error) {
	result := contract.ProfileDTO{ID: p.ID, Name: p.Name, Mode: p.Mode, EngineVersion: p.EngineVersion, RuleVersion: p.RuleVersion, Concurrency: p.Concurrency, NextPosition: p.NextPosition, TotalCount: p.TotalCount, TotalHits: p.TotalHits, Status: p.Status, Cancelled: p.Cancelled, LastError: p.LastError, UpdatedAtMs: p.UpdatedAtMs}
	err := json.Unmarshal(p.PlanJSON, &result.Plan)
	return result, err
}

// GetProfile 职责：按编号读取档案。使用：续扫和更新前调用。边界：缺失时返回记录不存在。
func GetProfile(id string) (p model.Profile, err error) {
	db, err := database()
	if err != nil {
		return p, err
	}
	err = db.Where("id = ? AND status <> ?", id, "importing").First(&p).Error
	return p, err
}

// ListProfiles 职责：按模式列出档案。使用：最近更新优先。边界：迁移中的半成品不可见。
func ListProfiles(mode string) ([]contract.ProfileDTO, error) {
	db, err := database()
	if err != nil {
		return nil, err
	}
	var profiles []model.Profile
	if err = db.Where("mode = ? AND status <> ?", mode, "importing").Order("updated_at_ms DESC, id ASC").Find(&profiles).Error; err != nil {
		return nil, err
	}
	out := make([]contract.ProfileDTO, 0, len(profiles))
	for _, p := range profiles {
		v, err := Project(p)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// clearChildren 职责：清空关联表。使用：删除和替换共用。边界：只接受当前事务句柄。
func clearChildren(tx *gorm.DB, id string) error {
	if err := tx.Where("profile_id = ?", id).Delete(&model.Hit{}).Error; err != nil {
		return err
	}
	return tx.Where("profile_id = ?", id).Delete(&model.SeedList{}).Error
}

// ReplaceProfile 职责：新建或整体替换档案。使用：规则或版本变化时调用。边界：重置命中与偏移，任一步失败回滚。
// 逻辑流：编码列表，清除原有子表，写入零水位快照，再保存新列表。
func ReplaceProfile(p *model.Profile, seeds []int32) error {
	db, err := database()
	if err != nil {
		return err
	}
	blob, err := EncodeSeeds(seeds)
	if err != nil {
		return err
	}
	if p.ID == "" || p.TotalCount <= 0 || len(seeds) > 0 && int64(len(seeds)) != p.TotalCount {
		return errors.New("档案来源长度无效")
	}
	p.NextPosition, p.TotalHits, p.Status, p.Cancelled, p.LastError = 0, 0, "ready", false, ""
	p.UpdatedAtMs = time.Now().UnixMilli()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := clearChildren(tx, p.ID); err != nil {
			return err
		}
		if err := tx.Save(p).Error; err != nil {
			return err
		}
		if len(blob) == 0 {
			return nil
		}
		return tx.Create(&model.SeedList{ProfileID: p.ID, Count: len(seeds), SeedsBlob: blob}).Error
	})
}

// UpdateProfile 职责：保存名称、并发和状态。使用：计划不变及任务终态使用。边界：不覆盖命中与水位。
func UpdateProfile(p *model.Profile) error {
	db, err := database()
	if err != nil {
		return err
	}
	p.UpdatedAtMs = time.Now().UnixMilli()
	result := db.Model(&model.Profile{}).Where("id = ? AND next_position = ? AND total_hits = ?", p.ID, p.NextPosition, p.TotalHits).Select("Name", "Concurrency", "Status", "Cancelled", "LastError", "UpdatedAtMs", "UpdatedAt").Updates(p)
	return changed(result)
}

// changed 职责：校验写入命中行数。使用：防止失效快照覆盖。边界：零行视为冲突。
func changed(r *gorm.DB) error {
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return errors.New("档案已变化，请重新读取")
	}
	return nil
}

// DeleteProfile 职责：删除档案和其关联数据。使用：服务确认未扫描后调用。边界：缺失档案不清除其他记录。
func DeleteProfile(id string) error {
	db, err := database()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := clearChildren(tx, id); err != nil {
			return err
		}
		return changed(tx.Where("id = ?", id).Delete(&model.Profile{}))
	})
}
