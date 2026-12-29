package store

// 文件职责：原子追加命中与读取分页。使用：扫描器确认连续前缀时调用。边界：流式导出不持有全量命中。

import (
	"DysonSphereBox/constant/seed"
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/scanner"
	model "DysonSphereBox/model/seed"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"time"
)

// insertHits 职责：分批写入命中。使用：扫描与迁移共用传入事务。边界：序号由确认总数派生。
func insertHits(tx *gorm.DB, id string, seq int64, hits []scanner.Hit) error {
	if len(hits) == 0 {
		return nil
	}
	rows := make([]model.Hit, len(hits))
	for i, h := range hits {
		indexes, err := json.Marshal(h.Indexes)
		if err != nil {
			return err
		}
		rows[i] = model.Hit{ProfileID: id, Seq: seq + int64(i), Position: h.Position, Seed: h.Seed, IndexesJSON: indexes}
	}
	return tx.CreateInBatches(rows, 500).Error
}

// CommitScanBatch 职责：在一个事务中提交命中和水位。使用：仅接收有序连续批次。边界：失败时数据库和内存游标均保持原值。
// 逻辑流：校验偏移及命中顺序，以旧水位做条件更新，批量插入命中，提交成功后更新调用方快照。
func CommitScanBatch(p *model.Profile, b scanner.Commit, status string) error {
	db, err := database()
	if err != nil {
		return err
	}
	if b.Position != p.NextPosition || b.NextPosition <= b.Position || b.NextPosition > p.TotalCount {
		return errors.New("扫描水位不连续")
	}
	prev := b.Position - 1
	for _, h := range b.Hits {
		if h.Position <= prev || h.Position >= b.NextPosition || h.Seed < 0 || h.Seed > seed.MaxSeed {
			return errors.New("命中顺序或位置无效")
		}
		prev = h.Position
	}
	updated := time.Now().UnixMilli()
	count := p.TotalHits + int64(len(b.Hits))
	err = db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Profile{}).Where("id = ? AND next_position = ? AND total_hits = ?", p.ID, p.NextPosition, p.TotalHits).Updates(map[string]any{"next_position": b.NextPosition, "total_hits": count, "status": status, "updated_at_ms": updated, "cancelled": status == "cancelled"})
		if err := changed(res); err != nil {
			return err
		}
		return insertHits(tx, p.ID, p.TotalHits, b.Hits)
	})
	if err == nil {
		p.NextPosition, p.TotalHits, p.Status, p.UpdatedAtMs, p.Cancelled = b.NextPosition, count, status, updated, status == "cancelled"
	}
	return err
}

// GetHitsPage 职责：读取档案中的一页命中。使用：使用联合索引定位。边界：计数与内容来自同一事务。
func GetHitsPage(id string, page int) (out contract.HitPage, err error) {
	db, err := database()
	if err != nil {
		return out, err
	}
	if page < 1 || page > seed.MaxSeed/seed.PageSize+1 {
		return out, errors.New("页码无效")
	}
	out = contract.HitPage{ProfileID: id, Page: page, PageSize: seed.PageSize, Items: []contract.HitDTO{}}
	err = db.Transaction(func(tx *gorm.DB) error {
		var p model.Profile
		if err := tx.Select("total_hits").Where("id = ? AND status <> ?", id, "importing").First(&p).Error; err != nil {
			return err
		}
		out.TotalHits = p.TotalHits
		var rows []model.Hit
		if err := tx.Where("profile_id = ? AND seq >= ?", id, (page-1)*seed.PageSize).Order("seq").Limit(seed.PageSize).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			h := contract.HitDTO{Seed: row.Seed, Position: row.Position}
			if err := json.Unmarshal(row.IndexesJSON, &h.Indexes); err != nil {
				return err
			}
			out.Items = append(out.Items, h)
		}
		return nil
	})
	return out, err
}

// StreamHits 职责：按命中序号分块导出。使用：读取启动时的确认快照。边界：每批释放连接后调用写文件回调。
func StreamHits(id string, emit func(int32) error) error {
	p, err := GetProfile(id)
	if err != nil {
		return err
	}
	db, err := database()
	if err != nil {
		return err
	}
	for offset := int64(0); offset < p.TotalHits; {
		var rows []model.Hit
		if err := db.Select("seq", "seed").Where("profile_id = ? AND seq >= ? AND seq < ?", id, offset, p.TotalHits).Order("seq").Limit(2048).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return errors.New("导出时档案内容已变化")
		}
		for _, v := range rows {
			if v.Seq != offset {
				return errors.New("命中序号缺失")
			}
			if err := emit(v.Seed); err != nil {
				return err
			}
			offset++
		}
	}
	return nil
}
