package workflowjournal

// 文件职责：支持服务在输入校验前占用身份、在真实配置装载后绑定图；使用：Generate 生命周期；边界：不接触请求实体，容量不足只关闭跟踪，不执行或取消业务。

import (
	"DysonSphereBox/helper/blueprint/build/workflow"
)

// Reserve 职责：在任何取消旧任务或校验输入之前原子占用新身份；使用：服务 Generate 入口；边界：无图无事件，必须以 BindPlan 或 FinishBeforeStart 完结，同 ID 拒绝。
func (s *Store) Reserve(taskID string) (*Writer, error) {
	return s.start(taskID, workflow.PlanDescription{}, "running", "pending", "等待装载实际冻结计划")
}

// BindPlan 职责：将已预留任务绑定到实际执行的冻结图；使用：WithWorkflowStart 回调；边界：只能绑定一次，容量不足保留指纹及不可用说明，不能因此改变业务结果。
func (w *Writer) BindPlan(graph workflow.PlanDescription) error {
	if w == nil || w.store == nil {
		return fault("invalid_argument", "写入能力为空")
	}
	raw, marshalErr := marshalGraph(graph)
	return w.bindGraph(raw, marshalErr, graph.Fingerprint, workflow.DescriptionKey{})
}

// BindSource 职责：按实际编译实例绑定任务图。使用：服务收到本次生成的只读计划后调用。
// 边界：仅查本日志仍保留的图，未命中在锁外展开。并发首次登记允许各自构建，入库时仍核对字节与容量。
func (w *Writer) BindSource(source workflow.DescriptionSource) error {
	if w == nil || w.store == nil {
		return fault("invalid_argument", "写入能力为空")
	}
	key, fingerprint := source.Identity()
	s := w.store
	s.mu.Lock()
	s.initialize()
	s.prune()
	if err := w.pending(); err != nil {
		s.mu.Unlock()
		return err
	}
	var raw []byte
	for _, entry := range s.entries {
		if fingerprint != "" && entry.source == key && entry.fingerprint == fingerprint && len(entry.graph) != 0 {
			raw = entry.graph
			break
		}
	}
	s.mu.Unlock()
	var err error
	if raw == nil {
		raw, err = marshalGraph(source.Describe())
	}
	return w.bindGraph(raw, err, fingerprint, key)
}

// bindGraph 职责：统一处理完整描述和按需来源的绑定。使用：准备好只读字节后重新加锁。
// 边界：无论是否命中，都重新核对任务能力、一次性、过期和每项容量，旧记录被并发清理也不能漏记新增占用。
func (w *Writer) bindGraph(raw []byte, marshalErr error, fingerprint string, key workflow.DescriptionKey) error {
	s := w.store
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initialize()
	s.prune()
	if err := w.pending(); err != nil {
		return err
	}
	entry := w.entry
	entry.fingerprint = bounded(fingerprint, 256)
	if marshalErr != nil || fingerprint == "" || len(fingerprint) > 256 {
		entry.trackingCode = "invalid_argument"
		entry.trackingMessage = "冻结图无效，跟踪不可用"
		return fault("invalid_argument", entry.trackingMessage)
	}
	raw, added, graphBytes := s.admitGraph(raw)
	if len(raw) > s.limits.MaxGraphBytes || len(raw) > s.limits.MaxTaskBytes || graphBytes > s.limits.MaxTotalBytes {
		entry.trackingCode = "capacity"
		entry.trackingMessage = "冻结图超过日志容量，生成继续但执行轨迹不可用"
		return fault("capacity", entry.trackingMessage)
	}
	for s.bytes+added > s.limits.MaxTotalBytes {
		if !s.dropOldestEvent() {
			entry.trackingCode = "capacity"
			entry.trackingMessage = "日志总容量不足，执行轨迹不可用"
			return fault("capacity", entry.trackingMessage)
		}
	}
	entry.source = key
	entry.graph = raw
	entry.bytes += len(raw)
	s.bytes += added
	entry.trackingCode = ""
	entry.trackingMessage = ""
	return nil
}

// pending 职责：检查一次性绑定能力。使用：持锁查询图之前和提交时都核对。边界：关闭、过期、终态、已登记均拒绝。
func (w *Writer) pending() error {
	if err := w.writable(); err != nil {
		return err
	}
	if w.entry.fingerprint != "" || w.entry.trackingCode != "pending" {
		return fault("conflict", "任务已经绑定冻结图")
	}
	return nil
}

// FinishBeforeStart 职责：结束尚未成功装载方案的预留任务；使用：服务输入校验、取消等待或配置装载失败；边界：无图无引擎事件，已绑定计划时拒绝。
func (w *Writer) FinishBeforeStart(code, message string) error {
	if w == nil || w.store == nil {
		return fault("invalid_argument", "写入能力为空")
	}
	s := w.store
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initialize()
	s.prune()
	if err := w.writable(); err != nil {
		return err
	}
	entry := w.entry
	if entry.fingerprint != "" || len(entry.graph) > 0 {
		return fault("conflict", "任务已经开始执行冻结方案")
	}
	entry.state = "failed-before-start"
	entry.finished = s.now()
	entry.code = bounded(code, 128)
	entry.message = bounded(message, 2048)
	entry.trackingCode = ""
	entry.trackingMessage = ""
	return nil
}
