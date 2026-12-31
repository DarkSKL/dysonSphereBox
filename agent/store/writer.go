package store

// 文件职责：把会话写入合并到单消费者有界队列。
// 使用：冷加载或新建时 Open，锁外 Put，删除时先 Tombstone 再 Delete，退出时 Shutdown。
// 边界：只覆盖会话、消息和黑板。游戏提交意图始终由 SubmitGameAction 同步写入。

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	a "DysonSphereBox/agent/constant"
	model "DysonSphereBox/agent/model"
	"gorm.io/gorm"
)

// Writer 职责：串行处理 SQLite 写回和删除屏障；使用：每个应用实例只启动一个；边界：锁只保护队列，数据库操作在锁外执行。
type Writer struct {
	contextFailed       atomic.Bool
	mu                  sync.Mutex
	stop                sync.Once
	stopErr             error
	slots               map[string]*slot
	sequence            uint64        // 给新脏批分配公平的队列顺序。
	wake, done, changed chan struct{} // 唤醒消费者、退出、批次状态变化。
	closed              bool
	cancel              context.CancelFunc
	db                  *gorm.DB
}

// slot 职责：为一个活跃会话保留一个合并槽；使用：失败时保留脏批并安排退避；边界：墓碑生效后仅允许删除屏障入队。
type slot struct {
	trimRevision uint64 // 同代裁剪水位。写回失败走 finish 合并，迟到的生产者不能复活已淘汰行。

	generation, ticket uint64        // 接受的会话代次和下一个批次的排队序号。
	pending            *batch        // 当前合并槽，消费时交换为 nil。
	busy, dead         bool          // 事务尚在执行、删除墓碑已经生效。
	barrier            chan struct{} // 仅在删除事务提交后关闭。
	retry              time.Time     // 下次允许重试的时间。
	backoff            time.Duration // 当前失败的退避间隔。
	err                error         // 保留到下一次成功的诊断。
}

// NewWriter 职责：启动唯一写回消费者；使用：数据库就绪后构建；边界：持有原连接池引用，不关闭数据库。
func NewWriter(db *gorm.DB) *Writer {
	ctx, cancel := context.WithCancel(context.Background())
	w := &Writer{db: db, cancel: cancel, slots: make(map[string]*slot), wake: make(chan struct{}, 1), done: make(chan struct{}), changed: make(chan struct{})}
	go w.consume(ctx)
	return w
}

// Open 职责：登记活跃代次；使用：仅由创建和恢复入口调用；边界：Put 不会隐式重建已删除的槽。
func (w *Writer) Open(id string, generation uint64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || id == "" || w.slots[id] != nil || len(w.slots) >= a.DefaultMaxSessions {
		return errors.New("会话写回槽不可用")
	}
	w.slots[id] = &slot{generation: generation}
	return nil
}

// signal 职责：唤醒消费者；使用：合并新任务或变更删除代次；边界：重复通知合并为一个。
func (w *Writer) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Put 职责：投递不可变行；使用：每次追加、元数据变化或黑板更新；边界：拒绝未登记和已删除代次，不等待磁盘。
func (w *Writer) Put(session model.Session, message *model.Message, board *model.Blackboard, removed ...string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.slots[session.ID]
	if w.closed || s == nil || s.dead || s.generation != session.Generation {
		return false
	}
	if message != nil && (message.SessionID != session.ID || message.MessageID == "" || s.trimRevision != 0 && message.Revision <= s.trimRevision) {
		return false
	}
	if len(removed) > 0 {
		if message == nil || message.Revision == 0 || message.Revision != session.Revision || len(removed) > a.DefaultMaxMessages+1 {
			return false
		}
		s.trimRevision = message.Revision
	}
	if s.pending == nil {
		w.sequence++
		s.ticket = w.sequence
		s.pending = &batch{session: session}
	}
	// 只对本次实际淘汰的 ID 处理一次。先抵消尚未保存的行，避免热窗口已裁剪后再按另一批边界二次选取。
	for _, id := range removed {
		if id == "" {
			continue
		}
		if message != nil && id == message.MessageID {
			// 超大工具组可能连同新消息一起被剔除，新号从未提交。
			message = nil
			continue
		}
		s.pending.evict(id)
	}
	s.pending.merge(session, message, board)
	w.signal()
	return true
}

// Tombstone 职责：阻断已删会话的所有迟到写入；使用：取消生产者前调用；边界：正在提交的事务由随后的单消费者屏障覆盖。
func (w *Writer) Tombstone(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.slots[id]; s != nil && !s.dead {
		s.dead = true
		s.pending = nil
		s.retry = time.Time{}
		s.err = nil
	}
}

// Delete 职责：有序投递删除并等待提交；使用：生产者退出后；边界：调用方超时也不撤销墓碑，后台继续重试。
func (w *Writer) Delete(ctx context.Context, id string) error {
	w.mu.Lock()
	s := w.slots[id]
	if w.closed || s == nil || !s.dead {
		w.mu.Unlock()
		return errors.New("会话尚未登记删除墓碑")
	}
	if s.barrier == nil {
		w.sequence++
		s.ticket = w.sequence
		s.barrier = make(chan struct{})
		s.pending = &batch{session: model.Session{ID: id}, remove: true}
		w.signal()
	}
	done := s.barrier
	w.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return errors.Join(ctx.Err(), w.Err())
	case <-w.done:
		return errors.New("写回队列已关闭")
	}
}

// next 职责：选择最早可运行批次；使用：唯一消费者；边界：失败会话退避期间不占用其他会话的执行位置。
func (w *Writer) next() (*batch, time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var selected *slot
	var delay time.Duration
	for _, s := range w.slots {
		if s.pending == nil {
			continue
		}
		if d := time.Until(s.retry); d > 0 {
			if delay == 0 || d < delay {
				delay = d
			}
			continue
		}
		if selected == nil || s.ticket < selected.ticket {
			selected = s
		}
	}
	if selected == nil {
		return nil, delay
	}
	b := selected.pending
	selected.pending = nil
	selected.busy = true
	return b, 0
}

// finish 职责：提交成功清脏，失败合并较新任务并限速重试；使用：每批事务完成后；边界：不重排已提交的删除屏障。
func (w *Writer) finish(b *batch, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.slots[b.session.ID]
	s.busy = false
	switch {
	case s.dead && !b.remove:
		// 旧事务已结束，后续只执行删除。
	case err != nil:
		s.err = fmt.Errorf("会话 %s 写回失败：%w", b.session.ID, err)
		s.backoff = min(time.Second, max(20*time.Millisecond, s.backoff*2))
		s.retry = time.Now().Add(s.backoff)
		if s.pending == nil {
			w.sequence++
			s.ticket = w.sequence
			s.pending = b
		} else {
			s.pending.merge(b.session, nil, b.board)
			for _, row := range b.derived {
				s.pending.derive(row)
			}
			for id := range b.retired {
				s.pending.evict(id)
			}
			for _, row := range b.messages {
				s.pending.merge(b.session, &row, nil)
			}
		}
	case b.remove:
		delete(w.slots, b.session.ID)
		close(s.barrier)
	default:
		s.err = nil
		s.backoff = 0
		s.retry = time.Time{}
	}
	close(w.changed)
	w.changed = make(chan struct{})
}

// consume 职责：按队列顺序执行事务；使用：空闲时只等唤醒，退避时等最早重试时间；边界：取消会传递给正在等待单连接的事务。
func (w *Writer) consume(ctx context.Context) {
	defer close(w.done)
	for ctx.Err() == nil {
		b, delay := w.next()
		if b != nil {
			db := w.db.WithContext(ctx)
			err := db.Transaction(b.commit)
			if err == nil && b.remove {
				// 原删除先提交。所有派生读取还要求父行存在，清理失败也不可见。
				if db.Where("session_id = ?", b.session.ID).Delete(&model.ContextRecord{}).Error != nil {
					w.contextFailed.Store(true)
				}
			}
			if err == nil && len(b.derived) > 0 {
				// 派生失败不得拖住真实聊天和删除屏障。
				if fail := db.Transaction(b.saveDerived); fail != nil {
					w.contextFailed.Store(true)
				}
			}
			w.finish(b, err)
			continue
		}
		var retry <-chan time.Time
		if delay > 0 {
			retry = time.After(delay)
		}
		select {
		case <-w.wake:
		case <-retry:
		case <-ctx.Done():
			return
		}
	}
}

// Err 职责：提供当前脏批诊断；使用：状态查询与超时返回；边界：对应批次成功后自动清除。
func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.slots {
		if s.err != nil {
			return s.err
		}
	}
	return nil
}

// Flush 职责：等待已登记的脏批全部提交；使用：关闭前排空队列；边界：不持锁等待，受调用方时限控制。
func (w *Writer) Flush(ctx context.Context) error {
	for {
		w.mu.Lock()
		var dirty bool
		for _, s := range w.slots {
			if s.busy || s.pending != nil {
				dirty = true
				break
			}
		}
		wait := w.changed
		w.mu.Unlock()
		if !dirty {
			return nil
		}
		select {
		case <-wait:
		case <-w.done:
			return errors.Join(errors.New("写回队列已关闭"), w.Err())
		case <-ctx.Done():
			return errors.Join(ctx.Err(), w.Err())
		}
	}
}

// Shutdown 职责：拒绝新任务、限时排空并收回消费者；使用：所有生产者退出后；边界：返回前确保无人继续使用数据库。
func (w *Writer) Shutdown(ctx context.Context) error {
	w.stop.Do(func() {
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
		w.stopErr = w.Flush(ctx)
		w.cancel()
		<-w.done
	})
	return w.stopErr
}
