package toolkit

// 文件职责：仅在一次推理内对比请求和证据。宿主负责授权、执行及逐条回填。
import (
	"crypto/sha256"
	"encoding/json"
	"strings"

	"DysonSphereBox/agent/harness"
)

type requestDigest [32]byte

// RequestDigest 保留大整数、游标和数组顺序，仅归一对象键序与空白。
func RequestDigest(name string, args json.RawMessage) requestDigest {
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(args)))
	decoder.UseNumber()
	if len(args) <= 1<<20 && json.Valid(args) && decoder.Decode(&value) == nil {
		args, _ = json.Marshal(value)
	}
	return sha256.Sum256(append([]byte(name+"\x00"), args...))
}

// Progress 仅由前台串行循环持有。批内只引用原调用号，跨轮只存摘要。
type Progress struct {
	reads            map[requestDigest]Observation
	writes           map[requestDigest]Observation
	evidence         map[requestDigest][32]byte
	stalled          int
	changed, failed  bool
	query, lastQuery string
	mixed, reminded  bool
	queryBatches     int
}

// Observation 只保留对已有回执的定位，禁止把原结果冒充新执行。
type Observation struct{ ID, Status, Operation string }

func (p *Progress) BeginBatch() {
	p.reads = make(map[requestDigest]Observation)
	p.changed, p.failed = false, false
	p.query, p.mixed = "", false
	if p.writes == nil {
		p.writes = make(map[requestDigest]Observation)
		p.evidence = make(map[requestDigest][32]byte)
	}
}

func batchRead(c harness.Capability) bool {
	return c.ReadOnly && !c.Destructive && !c.ForegroundOnly && (c.Kind == harness.GameQuery || c.Kind == harness.BoxRead)
}

// Duplicate 在权限及参数复核后使用。任何潜在写入均隔断本批观察。
func (p *Progress) Duplicate(c harness.Capability, key requestDigest) Observation {
	if batchRead(c) {
		return p.reads[key]
	}
	clear(p.reads)
	if c.Kind == harness.GameAction {
		return p.writes[key]
	}
	return Observation{}
}

// Observe 只忽略根层采样时钟，保留进度、库存、游标、位置等所有业务字段。
func (p *Progress) Observe(c harness.Capability, key requestDigest, id, status, receiptStatus, raw string, failed bool) {
	// 同一查询变参只触发建议，不影响下方按完整请求和证据判断的停机条件。
	if c.Kind == harness.ContextMemory || c.Kind == harness.Coordination || c.Name == "load_tools" {
		return
	}
	if !batchRead(c) || failed || p.query != "" && p.query != c.Name {
		p.mixed = true
	}
	p.query = c.Name
	if c.Kind == harness.GameAction && (status == "pending" || status == "unknown" || status == "approval_required" || status == "partial" || status == "no_record") {
		var reply struct {
			Data struct {
				OperationID string `json:"operationId"`
			}
		}
		_ = json.Unmarshal([]byte(raw), &reply)
		if id != "" {
			p.writes[key] = Observation{ID: id, Status: status, Operation: reply.Data.OperationID}
		}
	}
	if batchRead(c) && !failed && id != "" && (status == "done" || status == "no_record") {
		p.reads[key] = Observation{ID: id, Status: status}
	}
	// 只有宿主确认 applied 才重置游戏观察。已满足、无变化仍真实执行与回填，
	// 但同参时不把新操作号、时钟或预演编号当成目标进展。正文没有决定权。
	if !failed && status == "done" && (c.Kind == harness.BoxWrite || c.Kind == harness.GameAction && receiptStatus == "applied") {
		clear(p.evidence)
		p.changed = true
		return
	}
	if c.Kind == harness.GameAction && (receiptStatus == "satisfied" || receiptStatus == "unchanged") {
		raw = "no_change"
	}
	digest := sha256.Sum256([]byte(raw))
	if (c.Kind == harness.GameQuery || c.Kind == harness.GameStream) && (strings.Contains(raw, `"tick"`) || strings.Contains(raw, `"gameSeconds"`)) {
		var obj map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &obj) == nil && obj != nil {
			delete(obj, "tick")
			delete(obj, "gameSeconds")
			var data map[string]json.RawMessage
			if json.Unmarshal(obj["data"], &data) == nil && data != nil {
				delete(data, "tick")
				delete(data, "gameSeconds")
				obj["data"], _ = json.Marshal(data)
			}
			digest = sha256.Sum256([]byte(ResultJSON(obj)))
		}
	}
	p.changed = p.changed || p.evidence[key] != digest
	p.failed = p.failed || failed
	p.evidence[key] = digest
}

// EndBatch 只终止连续无新证据的批次。正常刷新仍可取得新状态，受原轮数上限约束。
func (p *Progress) EndBatch() (hint string, stop bool) {
	if p.mixed || p.query == "" {
		p.queryBatches = 0
	} else if p.query == p.lastQuery {
		p.queryBatches++
	} else {
		p.queryBatches = 1
	}
	p.lastQuery = p.query
	if p.changed {
		p.stalled = 0
		if p.queryBatches >= 3 && !p.reminded {
			p.reminded = true
			return "连续多批使用同一查询。已有证据足以回答就收尾，缺什么就精确查什么，明确需要全量时才沿游标继续。", false
		}
		return "", false
	}
	p.stalled++
	if p.stalled >= 3 {
		return "连续三批未获得新证据，已停止重复调用。保留最近执行事实，未决动作仅按原号核实。", true
	}
	if p.failed && p.stalled >= 2 {
		return "连续重复失败，已停止本次调用。请核对最近的错误与执行回执后再继续。", true
	}
	return "上轮没有新证据。复用已有结果，换用不同依据或报告阻塞。禁重放写入，等待变化时仅按需刷新。", false
}
