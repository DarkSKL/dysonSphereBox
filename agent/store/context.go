package store

// 文件职责：派生版本、额度及租户隔离。使用：管理事务与写回消费者共用。边界：调用前由宿主核实身份。
import (
	m "DysonSphereBox/agent/model"
	"context"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"time"
)

var (
	Invalid     = errors.New("INVALID_ARGUMENT")
	Conflict    = errors.New("REVISION_CONFLICT")
	Unavailable = errors.New("NOT_AVAILABLE")
	Budget      = errors.New("BUDGET_EXCEEDED")
	Busy        = errors.New("BUSY")
)

// ContextStore 职责：所有读写绑定租户；使用：每个请求传递独立上下文；边界：禁止模型指定所有者。
type ContextStore struct {
	DB    *gorm.DB
	Owner string
}

// Query 仅返回当前版本，作废记录和配置必须显式取用。
func (s ContextStore) Query(kind string) *gorm.DB {
	q := s.DB.Model(&m.ContextRecord{}).Where("owner = ? AND owner <> '' AND kind = ? AND current = ? AND status <> ?", s.Owner, kind, true, "deleted")
	return q.Where("(session_id = ? OR session_id IN (SELECT id FROM agent_sessions))", "")
}

// Get 职责：按不透明标识重读；边界：未授权和不存在同码。
func (s ContextStore) Get(kind, id string) (r m.ContextRecord, err error) {
	res := s.Query(kind).Where("id = ?", id).Limit(1).Find(&r)
	if res.Error != nil {
		return r, res.Error
	}
	if res.RowsAffected == 0 {
		return r, Unavailable
	}
	return r, nil
}

// Write 职责：事务内校验旧版并递增；使用：版本零仅新建；边界：删除清空所有版本正文。
func (s ContextStore) Write(r *m.ContextRecord) error {
	if s.Owner == "" || r.Owner != "" && r.Owner != s.Owner {
		return Unavailable
	}
	now := time.Now().UnixMilli()
	if r.Revision > 0 {
		old := s.Query(r.Kind).Where("id = ? AND revision = ?", r.ID, r.Revision).Update("current", false)
		if old.Error != nil {
			return old.Error
		}
		if old.RowsAffected != 1 {
			return Conflict
		}
		if r.Status == "deleted" {
			if err := s.DB.Where("owner=? AND id=?", s.Owner, r.ID).Delete(&m.ContextRecord{}).Error; err != nil {
				return err
			}
			*r = m.ContextRecord{ID: r.ID, Revision: r.Revision, Kind: r.Kind, Status: "deleted"}
		}
	} else if r.ID == "" {
		r.ID = uuid.NewString()
	}
	r.Owner = s.Owner
	r.Revision++
	r.Current = true
	r.CreatedAt = now
	r.UpdatedAt = now
	if r.Kind != "settings" && r.Status != "deleted" {
		var size int64
		if err := s.DB.Model(&m.ContextRecord{}).Where("owner=? AND kind <> ?", s.Owner, "settings").Select("coalesce(sum(length(cast(body||conditions||limitations||evidence as blob))),0)").Scan(&size).Error; err != nil {
			return err
		}
		if size+int64(len(r.Body)+len(r.Conditions)+len(r.Limitations)+len(r.Evidence)) > 32<<20 {
			return errors.New("LIMIT")
		}
	}
	return s.DB.Create(r).Error
}

// Transaction 职责：提交前复核；边界：上层只传受控的短操作。
func (s ContextStore) Transaction(f func(ContextStore) error) error {
	if s.Owner == "" || s.DB == nil {
		return Unavailable
	}
	return s.DB.Transaction(func(tx *gorm.DB) error { return f(ContextStore{tx, s.Owner}) })
}

// Totals 职责：按发出日本地时间合计；使用：未结算独立展示；边界：零和未知分开。
func (s ContextStore) Totals(day string) (int, int, error) {
	var totals struct{ Used, Reserved int }
	err := s.DB.Model(&m.LearningUsage{}).Where("owner=? AND day=?", s.Owner, day).Select("coalesce(sum(actual),0) as used, coalesce(sum(case when actual is null then reserved else 0 end),0) as reserved").Scan(&totals).Error
	return totals.Used, totals.Reserved, err
}

// Reserve 职责：预留和锁定样本在同一事务，成功后才允许借用。
func (s ContextStore) Reserve(sample m.ContextRecord, slot string, job string, bound, limit int) error {
	return s.Transaction(func(tx ContextStore) error {
		current, err := tx.Get("sample", sample.ID)
		if err != nil || current.Status != "active" || current.Revision != sample.Revision || current.Owner != sample.Owner {
			return Unavailable
		}
		settings, err := tx.Get("settings", "config")
		if err != nil || strconv.FormatUint(settings.Revision, 10) != slot {
			return Conflict
		}
		day := time.Now().Format(time.DateOnly)
		used, reserved, err := tx.Totals(day)
		if err != nil {
			return err
		}
		if bound <= 0 || bound > limit-used-reserved {
			return Budget
		}
		current.Status = "pending"
		if err = tx.Write(&current); err != nil {
			return err
		}
		return tx.DB.Create(&m.LearningUsage{Owner: s.Owner, Sample: sample.ID, Day: day, Revision: 1, JobID: job, SlotRevision: settings.Revision, State: "reserved", Reserved: bound}).Error
	})
}

// Settle 职责：未知用量保留，晚到回执只核算原作业；边界：独立于样本删除。
func (s ContextStore) Settle(job, state string, actual *int) error {
	if actual != nil && *actual < 0 {
		actual = nil
	}
	return s.DB.Model(&m.LearningUsage{}).Where("owner=? AND job_id=? AND state=?", s.Owner, job, "reserved").Updates(map[string]any{"actual": actual, "state": state, "revision": 2}).Error
}

// PutContext 职责：会话写回合并；使用：只接收小型不可变派生行；边界：旧代次与超额拒绝。
func (w *Writer) PutContext(r m.ContextRecord) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.slots[r.SessionID]
	if w.closed || s == nil || s.dead || s.generation != r.Generation || r.Owner == "" || r.ID == "" || len(r.Body) > 8192 {
		return false
	}
	if s.pending == nil {
		w.sequence++
		s.ticket = w.sequence
		s.pending = &batch{session: m.Session{ID: r.SessionID, Generation: r.Generation}}
	}
	if !s.pending.derive(r) {
		return false
	}
	w.signal()
	return true
}

// derive 职责：同标识只留最新值；边界：统计及检查点可重建。
func (b *batch) derive(r m.ContextRecord) bool {
	if r.Kind == "memory" && (strings.TrimSpace(r.Body) == "" || strings.TrimSpace(r.Body) == "[]" || strings.TrimSpace(r.Body) == "null") {
		return false
	}
	if b.derived == nil {
		b.derived = make(map[string]m.ContextRecord)
	}
	if old, ok := b.derived[r.ID]; ok {
		if old.Revision >= r.Revision {
			return true
		}
	} else if len(b.derived) >= 64 {
		return false
	}
	b.derived[r.ID] = r
	return true
}

// saveDerived 职责：仅持久化仍有对应会话的派生；边界：派生失败由独立事务处理。
func (b *batch) saveDerived(tx *gorm.DB) error {
	var count int64
	if err := tx.Model(&m.Session{}).Where("id=?", b.session.ID).Count(&count).Error; err != nil || count == 0 {
		return err
	}
	for _, row := range b.derived {
		if row.Revision == 0 {
			continue
		}
		if row.Kind == "memory" && (strings.TrimSpace(row.Body) == "" || strings.TrimSpace(row.Body) == "[]" || strings.TrimSpace(row.Body) == "null") {
			continue
		}
		s := ContextStore{tx, row.Owner}
		var current m.ContextRecord
		result := s.Query(row.Kind).Where("id=?", row.ID).Limit(1).Find(&current)
		if result.Error != nil {
			return result.Error
		}
		if current.Revision >= row.Revision || current.Status == "disabled" || current.Status == "archived" {
			continue
		}
		var tombstones int64
		if err := tx.Model(&m.ContextRecord{}).Where("owner=? AND id=? AND status=?", row.Owner, row.ID, "deleted").Count(&tombstones).Error; err != nil {
			return err
		}
		if tombstones > 0 {
			continue
		}
		if current.ID != "" && (current.SessionID != row.SessionID || current.Source != row.Source) {
			continue
		}
		if row.Kind == "sample" && current.ID != "" {
			continue
		}
		if row.Kind == "sample" && row.Source == "counter" {
			// 失败只触发撤下，绝不自动确认修订。保留来源版本便于复核。
			if err := s.suspendExperience(row); err != nil {
				return err
			}
		}
		if row.Kind == "stat" || row.Kind == "diagnostic" || row.Kind == "memory" || row.Kind == "checkpoint" {
			if err := tx.Where("owner=? AND id=? AND kind=?", row.Owner, row.ID, row.Kind).Delete(&m.ContextRecord{}).Error; err != nil {
				return err
			}
			row.Current = true
			row.CreatedAt = time.Now().UnixMilli()
			row.UpdatedAt = row.CreatedAt
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			continue
		}
		row.Revision = current.Revision
		if err := s.Write(&row); err != nil {
			return err
		}
	}
	return nil
}

// ContextFailed 报告当前进程内曾发生的派生失败。
func (w *Writer) ContextFailed() bool { return w.contextFailed.Load() }

// ContextTimeout 职责：约束管理访问；使用：服务转发；边界：不沿用到模型任务。
func ContextTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

// suspendExperience 职责：遇到同版本反例立即退出可信集合；使用：独立事件入库；边界：不改变已禁用和用户资料。
func (s ContextStore) suspendExperience(row m.ContextRecord) error {
	if row.Fingerprint == "" {
		return Unavailable
	}
	var rows []m.ContextRecord
	if err := s.Query("experience").Where("session_id=? AND fingerprint=? AND status=?", row.SessionID, row.Fingerprint, "trusted").Limit(24).Find(&rows).Error; err != nil {
		return err
	}
	for _, v := range rows {
		v.Status = "suspect"
		v.Evidence = row.ID
		if err := s.Write(&v); err != nil {
			return err
		}
	}
	return nil
}
