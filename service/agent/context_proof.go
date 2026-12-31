package agent

// 文件职责：仅为当前运行中已执行的完整只读单项批签发回执凭证。
// 使用：结算并保存后登记，投影时对授权后的实际协议内容二次比对。
// 边界：无跨请求缓存；未知、异步、复用、摘要和缺少上下文的查询都不产生凭证。

import (
	"DysonSphereBox/agent/harness"
	"crypto/sha256"
	"encoding/json"
)

// queryProof 职责：链接两条宿主消息；使用：同次运行回放；边界：不保留原始载荷。
type queryProof struct {
	assistant, receipt string            // 真实持久化消息号。
	read               harness.ReadProof // 结算时版本及字节摘要。
}

// proofDigest 职责：校验有效 JSON；使用：入参和回执逐字节复核；边界：空值或无效 JSON 不作证。
func proofDigest(text string) [32]byte {
	if !json.Valid([]byte(text)) {
		return [32]byte{}
	}
	return sha256.Sum256([]byte(text))
}

// recordQuery 职责：核实真实业务类型及终态；使用：缓存限幅和完整落账之后；边界：静态文档、操作、续页器及未知类别不能自行宣称只读。
func (t *contextTurn) recordQuery(round int, assistant, result ChatMessage, o toolOutcome) {
	c := o.cap
	if !completeObservation(result.Content) || !o.invoked || !c.BackgroundReadable() || c.Kind != harness.BoxRead && c.Kind != harness.GameQuery || c.Name == "" || c.Major < 1 || len(assistant.ToolCalls) != 1 || assistant.Content != "" || assistant.ID == "" || result.ID == "" || assistant.GroupID != t.scope.GroupID || result.GroupID != t.scope.GroupID || result.TaskID != "" || result.IsError || result.Status != "done" || o.unsubmitted || o.emptyPage {
		return
	}
	if c.Kind == harness.GameQuery && (t.revision.GameSessionID == "" || t.revision.ControlEpoch == 0 || t.revision.Catalog == 0 || c.CatalogCurrent == nil || !c.CatalogCurrent()) {
		return
	}
	call := assistant.ToolCalls[0]
	if call.ID == "" || call.ID != result.ToolCallID || call.Name != c.ToolName || result.ToolName != call.Name || !t.current() {
		return
	}
	args := call.Arguments
	if args == "" {
		args = "{}"
	}
	proof := harness.ReadProof{Scope: t.scope, Revision: t.revision, Tool: c.Name, CallID: call.ID, Round: round, Arguments: proofDigest(args), Result: proofDigest(result.Content)}
	if proof.Arguments == [32]byte{} || proof.Result == [32]byte{} {
		return
	}
	if t.proofs == nil {
		t.proofs = make(map[string]queryProof)
	}
	t.proofs[assistant.ID] = queryProof{assistant.ID, result.ID, proof}
}

// readProof 职责：只给完整且未变的消息对附证；使用：历史预算压缩后；边界：以副本验证，不恢复已被过滤的原文。
func (p *turnProjection) readProof(b historyBlock) harness.ReadProof {
	q, ok := p.proofs[b.source]
	if !ok || b.source == "" || q.assistant != b.source || b.receipt == "" || b.receipt != q.receipt || b.group != p.input.Scope.GroupID || len(b.messages) != 2 || len(b.messages[0].ToolCalls) != 1 {
		return harness.ReadProof{}
	}
	r := q.read
	c, ok := p.candidates[r.Tool]
	call, reply := b.messages[0].ToolCalls[0], b.messages[1]
	if !ok || !c.BackgroundReadable() || c.Kind != harness.GameQuery && c.Kind != harness.BoxRead || c.ToolName != call.Function.Name || call.ID != r.CallID || reply.Role != "tool" || reply.Name != c.ToolName || reply.ToolCallID != call.ID || r.Scope != p.input.Scope || r.Revision != p.input.Revision || r.Arguments != proofDigest(call.Function.Arguments) || r.Result != proofDigest(reply.Content) {
		return harness.ReadProof{}
	}
	return r
}
