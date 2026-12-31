package store

// 文件职责：幂等接收旧档案及分块数据。使用：仅首次迁移使用。边界：未完成档案不可见，下次从头重试。

import (
	"DysonSphereBox/constant/seed"
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/exchange"
	"DysonSphereBox/helper/seed/scanner"
	model "DysonSphereBox/model/seed"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"time"
)

// legacyGroup 职责：识别旧版独立邻星字段。使用：迁移到统一草稿。边界：只在导入时使用。
type legacyGroup struct {
	contract.SearchGroupDTO
	Nearby *struct {
		Spectr   string  `json:"spectr"`   // 旧版邻星光谱
		Distance float64 `json:"distance"` // 距离上限
		Count    int     `json:"count"`    // 最少邻星数量
	} `json:"nearby"` // 可选邻星条件
}

// legacyHeader 职责：还原旧游标和规则。使用：首次分块与校验时使用。边界：历史结果不以新引擎版本标记。
func legacyHeader(req contract.LegacyProfileImportRequest) (p model.Profile, plan contract.SearchPlanDTO, err error) {
	data, err := json.Marshal(req.Profile)
	if err != nil {
		return p, plan, err
	}
	var old struct {
		ID, Name, Version        string
		Concurrency              int
		Next, TotalHits, Updated int64
		Cancelled                bool
		Plan                     struct {
			contract.SearchPlanDTO
			Combine         string
			Groups          []legacyGroup
			ConditionGroups [][]legacyGroup
		}
	}
	if err = json.Unmarshal(data, &old); err != nil {
		return p, plan, err
	}
	plan = old.Plan.SearchPlanDTO
	rows := old.Plan.ConditionGroups
	if len(rows) == 0 && len(old.Plan.Groups) > 0 {
		if old.Plan.Combine == "Or" {
			rows = [][]legacyGroup{old.Plan.Groups}
		} else {
			for _, g := range old.Plan.Groups {
				rows = append(rows, []legacyGroup{g})
			}
		}
	}
	for _, row := range rows {
		var groups []contract.SearchGroupDTO
		for _, g := range row {
			if n := g.Nearby; n != nil {
				conditions, ok := g.Draft["conditions"].([]any)
				if !ok {
					return p, plan, errors.New("旧档案的邻星条件无法转换")
				}
				g.Draft["conditions"] = append(conditions, map[string]any{"kind": "SpectrDistance", "spectr": n.Spectr, "distanceCondition": map[string]any{"type": "Lte", "value": n.Distance}, "countCondition": map[string]any{"type": "Gte", "value": n.Count}})
			}
			groups = append(groups, g.SearchGroupDTO)
		}
		plan.ConditionGroups = append(plan.ConditionGroups, groups)
	}
	if _, err = exchange.CompileGroups(plan.Mode, plan.ConditionGroups); err != nil {
		return p, plan, err
	}
	if req.SeedCount < 0 || req.SeedCount > seed.MaxSeedListLength || plan.Start < 0 || plan.Start > plan.End || plan.End > seed.MaxSeed || old.ID == "" || len(old.ID) > 64 {
		return p, plan, errors.New("旧档案编号或种子范围无效")
	}
	plan.HasSeedList = req.SeedCount > 0
	plan.SeedCount = req.SeedCount
	next, total := old.Next-int64(plan.Start), int64(plan.End-plan.Start)+1
	if plan.HasSeedList {
		next, total = old.Next, int64(req.SeedCount)
	}
	if next < 0 || next > total || old.TotalHits < 0 || old.TotalHits > next {
		return p, plan, errors.New("旧档案进度与命中数量冲突")
	}
	b, err := json.Marshal(plan)
	if err != nil {
		return p, plan, err
	}
	p = model.Profile{ID: old.ID, Name: old.Name, Mode: plan.Mode, EngineVersion: old.Version, PlanJSON: b, Concurrency: max(1, old.Concurrency), NextPosition: next, TotalCount: total, TotalHits: old.TotalHits, Status: "paused", Cancelled: old.Cancelled, UpdatedAtMs: old.Updated}
	if p.UpdatedAtMs == 0 {
		p.UpdatedAtMs = time.Now().UnixMilli()
	}
	if p.Cancelled {
		p.Status = "cancelled"
	} else if next == total {
		p.Status = "completed"
	}
	return p, plan, nil
}

// ImportLegacyProfiles 职责：导入一个档案分块。使用：按 ID 跳过已存在的完整档案。边界：只在列表和命中数量均完整时发布。
// 逻辑流：校验档案快照，重试时清除半成品，顺序追加列表与命中，末块核对数量并原子发布。
func ImportLegacyProfiles(req contract.LegacyProfileImportRequest) (out contract.LegacyProfileImport, err error) {
	db, err := database()
	if err != nil {
		return out, err
	}
	p, plan, err := legacyHeader(req)
	if err != nil {
		return out, err
	}
	if req.Offset < 0 || req.SeedOffset < 0 || len(req.Seeds) > 32768 || len(req.Hits) > 2048 || req.Offset+int64(len(req.Hits)) > p.TotalHits || req.SeedOffset+len(req.Seeds) > req.SeedCount {
		return out, errors.New("迁移分块大小或位置无效")
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var prior model.Profile
		found := tx.Where("id = ?", p.ID).Limit(1).Find(&prior)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected > 0 && prior.Status != "importing" {
			out.Skipped = 1
			return nil
		}
		if req.Offset == 0 && req.SeedOffset == 0 {
			if err := clearChildren(tx, p.ID); err != nil {
				return err
			}
			pending := p
			pending.Status = "importing"
			pending.TotalHits = 0
			if err := tx.Save(&pending).Error; err != nil {
				return err
			}
		} else if found.RowsAffected != 1 || prior.TotalHits != req.Offset || !slices.Equal(prior.PlanJSON, p.PlanJSON) {
			return errors.New("旧档案分块不连续")
		}
		var list model.SeedList
		if plan.HasSeedList {
			if req.SeedOffset > 0 {
				if err := tx.Where("profile_id = ?", p.ID).First(&list).Error; err != nil {
					return err
				}
			}
			if list.Count != req.SeedOffset {
				return errors.New("迁移列表偏移不连续")
			}
			if len(req.Seeds) > 0 {
				blob, err := EncodeSeeds(req.Seeds)
				if err != nil {
					return err
				}
				list.ProfileID = p.ID
				list.Count += len(req.Seeds)
				list.SeedsBlob = append(list.SeedsBlob, blob...)
				if err := tx.Save(&list).Error; err != nil {
					return err
				}
			}
		}
		var seeds []int32
		if plan.HasSeedList && (len(req.Hits) > 0 || req.Final) {
			if list.Count != req.SeedCount {
				return errors.New("迁移列表未完整写入")
			}
			seeds, err = DecodeSeeds(list.SeedsBlob, list.Count)
			if err != nil {
				return err
			}
			if seeds[0] != plan.Start || seeds[len(seeds)-1] != plan.End {
				return errors.New("迁移列表边界不一致")
			}
		}
		hits := make([]scanner.Hit, len(req.Hits))
		for i, h := range req.Hits {
			pos := int64(h.Seed - plan.Start)
			if plan.HasSeedList {
				idx, ok := slices.BinarySearch(seeds, h.Seed)
				if !ok {
					return fmt.Errorf("种子 %d 不在原档案中", h.Seed)
				}
				pos = int64(idx)
			}
			if pos < 0 || pos >= p.NextPosition || i > 0 && pos <= hits[i-1].Position {
				return errors.New("旧命中记录超出扫描范围")
			}
			if plan.Mode == "star" && len(h.Indexes) == 0 {
				return errors.New("历史命中缺少恒星编号")
			}
			for _, index := range h.Indexes {
				if index < 0 || index >= plan.Params.StarCount {
					return errors.New("旧命中恒星编号无效")
				}
			}
			hits[i] = scanner.Hit{Seed: h.Seed, Position: pos, Indexes: h.Indexes}
		}
		if err := insertHits(tx, p.ID, req.Offset, hits); err != nil {
			return err
		}
		total := req.Offset + int64(len(hits))
		status := "importing"
		if req.Final {
			if total != p.TotalHits {
				return errors.New("旧档案的命中数量不完整")
			}
			status = p.Status
			out.Imported = 1
		}
		return changed(tx.Model(&model.Profile{}).Where("id = ? AND status = ?", p.ID, "importing").Updates(map[string]any{"status": status, "total_hits": total}))
	})
	return out, err
}
