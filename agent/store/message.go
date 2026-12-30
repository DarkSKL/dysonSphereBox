package store

// 文件职责：合并不可变写回任务并在单个事务中持久化。
// 使用：仅由 Writer 消费。边界：事务内所有操作严格使用 tx，已发送的游戏动作不随聊天删除。

import (
	"bytes"
	"sort"

	a "DysonSphereBox/agent/constant"
	model "DysonSphereBox/agent/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// batch 职责：合并同会话更新；使用：队列等待和重试；边界：只保留一个最新会话、一个黑板及最多一屏历史。
type batch struct {
	session  model.Session
	messages map[string]model.Message
	board    *model.Blackboard
	remove   bool
}

// merge 职责：独立合并两个版本序列；使用：入队或失败回填；边界：消息标识稳定，JSON 切片与生产者隔离。
func (b *batch) merge(session model.Session, message *model.Message, board *model.Blackboard) {
	if session.Revision > b.session.Revision {
		b.session = session
	}
	if board != nil && board.SessionID == session.ID && (b.board == nil || board.Revision > b.board.Revision) {
		row := *board
		row.Payload = bytes.Clone(row.Payload)
		b.board = &row
	}
	if message == nil || message.SessionID != session.ID || message.MessageID == "" {
		return
	}
	if b.messages == nil {
		b.messages = make(map[string]model.Message)
	}
	if _, ok := b.messages[message.MessageID]; ok {
		return
	}
	row := *message
	row.ToolCalls = bytes.Clone(row.ToolCalls)
	b.messages[row.MessageID] = row
	if len(b.messages) > a.DefaultMaxMessages {
		oldest := row
		for _, v := range b.messages {
			if v.Revision < oldest.Revision {
				oldest = v
			}
		}
		delete(b.messages, oldest.MessageID)
	}
}

// commit 职责：按持久化版本条件更新并追加消息；使用：单连接事务内部；边界：不从全局获取数据库，不在事务内发事件。
func (b *batch) commit(tx *gorm.DB) error {
	id := b.session.ID
	if b.remove {
		if err := tx.Where("session_id = ?", id).Delete(&model.Message{}).Error; err != nil {
			return err
		}
		if err := tx.Where("session_id = ?", id).Delete(&model.Blackboard{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&model.Session{}).Error
	}
	session := b.session
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"generation", "revision", "title", "auto_title", "updated_at", "system_prompt_sent"}),
		Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "excluded.generation > generation OR (excluded.generation = generation AND excluded.revision > revision)"}}},
	}).Create(&session).Error; err != nil {
		return err
	}
	if b.board != nil {
		board := *b.board
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "session_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"revision", "payload", "updated_at"}),
			Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "excluded.revision > revision"}}},
		}).Create(&board).Error; err != nil {
			return err
		}
	}
	if len(b.messages) == 0 {
		return nil
	}
	return b.appendMessages(tx)
}

// appendMessages 职责：按稳定 MessageID 去重并按版本保留最近历史；使用：消息批次；边界：兼容旧库的非唯一索引和零版本消息。
func (b *batch) appendMessages(tx *gorm.DB) error {
	id := b.session.ID
	keys := make([]string, 0, len(b.messages))
	for key := range b.messages {
		keys = append(keys, key)
	}
	var persisted []string
	if err := tx.Model(&model.Message{}).Where("session_id = ? AND message_id IN ?", id, keys).Pluck("message_id", &persisted).Error; err != nil {
		return err
	}
	exists := make(map[string]bool, len(persisted))
	for _, key := range persisted {
		exists[key] = true
	}
	rows := make([]model.Message, 0, len(b.messages))
	for key, m := range b.messages {
		if !exists[key] {
			rows = append(rows, m)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Revision < rows[j].Revision })
	if err := tx.CreateInBatches(&rows, 40).Error; err != nil {
		return err
	}
	recent := tx.Model(&model.Message{}).Select("id").Where("session_id = ?", id).Order("revision DESC, id DESC").Limit(a.DefaultMaxMessages)
	return tx.Where("session_id = ? AND id NOT IN (?)", id, recent).Delete(&model.Message{}).Error
}
