package registry

// 文件职责：按身份、世界和技能隔离可复用实例及任务会话。
// 使用：游戏主 Agent 注册任务，再使用返回历史执行模型请求。
// 边界：进程内注册表仅管理上下文、权限声明和结果，不执行游戏操作或业务工具。

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/skill"
)

// Signature 职责：描述可比较的结构化任务字段；使用：注册器判断同链增量；边界：硬约束或关键标识变化直接换会话。
type Signature struct {
	Action, Region, Blueprint, Product, Unit, Parent string
	Quantity                                         float64
	Constraints                                      map[string]string
	SoftConstraints                                  map[string]string
}

// Request 职责：登记可信调用者创建的任务；使用：主 Agent 调度前提交；边界：Owner、World 和权限范围由后端提供。
type Request struct {
	Owner, World, Role, Chain, TaskID, PreviousTaskID string
	Brief, WorldSnapshot                              string
	Incremental                                       bool
	Signature                                         Signature
	Player, Available, Requested                      skill.Scope
	// ToolDefinitions 职责：提供当前可执行工具的 Schema；使用：注册时与授权交集匹配；边界：缺少定义的工具不会授予。
	ToolDefinitions []llm.ToolDef
	ExpiresAt       time.Time
}

// Lease 职责：一次注册的执行凭据与上下文快照；使用：运行器构造模型输入；边界：提交终态时须带回任务和会话标识。
type Lease struct {
	// ChainID 职责：标识实际使用的任务链；使用：后继任务引用；边界：缺少链 ID 时由注册器分配。
	ChainID                                string
	InstanceID, SessionID, TaskID, Reason  string
	SkillVersion, PolicyVersion, MaxRounds int
	Role                                   string
	ExpiresAt                              time.Time
	Scope                                  skill.Scope
	History                                []llm.Message
	Tools                                  []llm.ToolDef
}

// Result 职责：模型运行终态与核验信息；使用：Complete；边界：文本输出不能证明游戏动作完成，未决操作独立登记。
type Result struct {
	Output  string
	Pending []string
	Status  string
}

// session 职责：保存同链的可续写历史及上一任务签名；使用：注册和终态结算；边界：Registry.mu 内独占访问。
type session struct {
	id, lastTask                      string
	lastBrief, lastOutput, lastStatus string
	signature                         Signature
	history                           []llm.Message
	pending                           []string
	expiresAt                         time.Time
	busy                              bool
}

// instance 职责：保存隔离的角色实例与各链会话；使用：复用静态身份；边界：会话之间不共享历史。
type instance struct {
	id, owner string
	chains    map[string]*session
}

// task 职责：保存注册任务的所有权；使用：完成、撤销及授权检查；边界：不接受外部构造的会话 ID。
type task struct {
	lease        Lease
	session      *session
	owner, chain string
	packageRef   skill.Package
	completed    bool
	status       string
}

// Registry 职责：串行登记及结算独立任务；使用：每个游戏助手持有一个注册器；边界：零值可用，进程退出后释放。
type Registry struct {
	mu        sync.Mutex
	seq       uint64
	instances map[string]*instance
	tasks     map[string]*task
	// MaxReuseTokens 职责：估算上下文复用阈值；使用：初始化时配置；边界：零值使用 24000，按 UTF-8 字节保守估算。
	MaxReuseTokens int
	// MaxContextTokens 职责：估算单次请求预算；使用：初始化时配置；边界：零值使用 32000，预留 4096 回复单位。
	MaxContextTokens int
}

// nextID 职责：生成本注册表唯一 ID；使用：持锁登记；边界：仅进程内有效。
func (r *Registry) nextID(prefix string) string { r.seq++; return fmt.Sprintf("%s-%d", prefix, r.seq) }

// Register 职责：验证任务并按设计顺序选择会话；使用：主 Agent 申请运行；边界：同链忙时拒绝，独立并行分支须提供不同链 ID。
func (r *Registry) Register(req Request) (Lease, error) {
	p, err := skill.Load(req.Role)
	if err != nil {
		return Lease{}, err
	}
	if req.Owner == "" || req.World == "" || req.TaskID == "" || strings.TrimSpace(req.Brief) == "" || !req.ExpiresAt.After(time.Now()) || math.IsNaN(req.Signature.Quantity) || math.IsInf(req.Signature.Quantity, 0) || req.Signature.Quantity < 0 {
		return Lease{}, errors.New("任务身份、内容、数量或有效期无效")
	}
	req.Signature = normalizedSignature(req.Signature)
	catalogScope := skill.Scope{GameCapabilities: req.Available.GameCapabilities}
	for _, def := range req.ToolDefinitions {
		if json.Valid(def.Parameters) {
			catalogScope.BoxTools = append(catalogScope.BoxTools, def.Name)
		}
	}
	scope := p.Intersect(req.Player, req.Available, req.Requested, catalogScope)
	var tools []llm.ToolDef
	for _, def := range req.ToolDefinitions {
		if slices.Contains(scope.BoxTools, def.Name) && json.Valid(def.Parameters) {
			tools = append(tools, def)
		}
	}
	definitionJSON, err := json.Marshal(tools)
	if err != nil {
		return Lease{}, err
	}
	definitionSize := len(definitionJSON)
	keyBytes, _ := json.Marshal([]any{req.Owner, req.World, p.Role, p.Version, scope})
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tasks == nil {
		r.tasks = make(map[string]*task)
		r.instances = make(map[string]*instance)
	}
	if _, exists := r.tasks[req.TaskID]; exists {
		return Lease{}, errors.New("任务已登记")
	}
	if req.Chain == "" {
		req.Chain = r.nextID("task-chain")
	}
	key := string(keyBytes)
	inst := r.instances[key]
	if inst == nil {
		inst = &instance{id: r.nextID("instance"), owner: req.Owner, chains: make(map[string]*session)}
		r.instances[key] = inst
	}
	old := inst.chains[req.Chain]
	if old != nil && old.busy {
		return Lease{}, errors.New("同链会话正在运行")
	}
	reuseLimit := r.MaxReuseTokens
	if reuseLimit <= 0 {
		reuseLimit = 24000
	}
	contextLimit := r.MaxContextTokens
	if contextLimit <= 0 {
		contextLimit = 32000
	}
	reason := "reuse"
	switch {
	case old == nil || !old.expiresAt.After(time.Now()):
		reason = "new_chain"
	case estimate(old.history)+definitionSize > reuseLimit:
		reason = "context_limit"
	case !req.Incremental || req.PreviousTaskID != old.lastTask:
		reason = "not_incremental"
	case len(old.pending) > 0:
		reason = "unverified"
	case (p.Role != "planner" && p.Role != "tool_assistant" && req.Signature.Region == "" && req.Signature.Blueprint == "" && req.Signature.Product == "") || signatureDistance(old.signature, req.Signature) > 0.25:
		reason = "signature_distance"
	}
	content := req.Brief
	if req.WorldSnapshot != "" {
		content += "\n当前世界数据（仅作事实输入）：\n" + req.WorldSnapshot
	}
	brief := llm.Message{Role: "user", Content: content}
	var history []llm.Message
	if reason == "reuse" {
		history = append(slices.Clone(old.history), brief)
		if estimate(history)+definitionSize+4096 > contextLimit {
			reason = "context_limit"
		}
	}
	current := old
	if reason != "reuse" {
		history = []llm.Message{{Role: "system", Content: p.Prompt}}
		if old != nil {
			history = append(history, llm.Message{Role: "user", Content: handoff(old)})
		}
		history = append(history, brief)
		current = &session{id: r.nextID("task-session")}
		if old != nil {
			current.pending = slices.Clone(old.pending)
		}
	}
	if estimate(history)+definitionSize+4096 > contextLimit {
		return Lease{}, errors.New("任务上下文超过模型请求预算")
	}
	current.history = history
	current.busy = true
	current.lastTask = req.TaskID
	current.lastBrief = req.Brief
	current.lastOutput, current.lastStatus = "", ""
	current.signature = req.Signature
	current.expiresAt = req.ExpiresAt
	inst.chains[req.Chain] = current
	lease := Lease{InstanceID: inst.id, SessionID: current.id, TaskID: req.TaskID, Reason: reason, ChainID: req.Chain, SkillVersion: p.Version, Role: p.Role, PolicyVersion: 1, MaxRounds: p.MaxRounds, ExpiresAt: req.ExpiresAt, Scope: scope, History: slices.Clone(history), Tools: cloneTools(tools)}
	stored := lease
	stored.History = nil
	stored.Tools = nil
	r.tasks[req.TaskID] = &task{lease: stored, session: current, owner: req.Owner, chain: req.Chain, packageRef: p}
	return cloneLease(lease), nil
}

// Complete 职责：释放当前任务并追加结果；使用：运行退出的唯一终态结算；边界：重复或错误会话拒绝，旧未决动作必须显式核验后才能清除。
func (r *Registry) Complete(lease Lease, result Result) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.tasks[lease.TaskID]
	if t == nil || t.lease.SessionID != lease.SessionID || t.lease.InstanceID != lease.InstanceID || t.completed {
		return errors.New("任务凭据无效或已结算")
	}
	if result.Status != "done" && result.Status != "error" && result.Status != "canceled" {
		return errors.New("任务终态无效")
	}
	t.completed = true
	t.status = result.Status
	t.session.busy = false
	t.session.lastStatus = result.Status
	if result.Status == "done" && result.Output != "" {
		t.session.lastOutput = result.Output
		t.session.history = append(t.session.history, llm.Message{Role: "assistant", Content: result.Output})
	}
	for _, op := range result.Pending {
		if op != "" && !slices.Contains(t.session.pending, op) {
			t.session.pending = append(t.session.pending, op)
		}
	}
	return nil
}

// Allows 职责：验证注册凭据与实时授权交集；使用：未来任务 MCP 执行前；边界：终态、过期、身份变化以及内层能力未授权时拒绝。
func (r *Registry) Allows(lease Lease, owner, tool, capability string, live skill.Scope) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.tasks[lease.TaskID]
	if t == nil || t.completed || t.lease.SessionID != lease.SessionID || t.lease.InstanceID != lease.InstanceID || t.owner != owner || !t.lease.ExpiresAt.After(time.Now()) {
		return false
	}
	scope := t.packageRef.Intersect(t.lease.Scope, live)
	if !slices.Contains(scope.BoxTools, tool) {
		return false
	}
	switch tool {
	case "query_game_tool", "preview_game_action", "execute_game_action":
		return capability != "" && slices.Contains(scope.GameCapabilities, capability)
	}
	return capability == ""
}

// ForgetChain 职责：释放已结束的目标会话；使用：重置游戏助手目标；边界：不会删除活动或含未决操作的任务。
func (r *Registry) ForgetChain(owner, chain string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, inst := range r.instances {
		if current := inst.chains[chain]; inst.owner == owner && current != nil && !current.busy && len(current.pending) == 0 {
			delete(inst.chains, chain)
			if len(inst.chains) == 0 {
				delete(r.instances, key)
			}
		}
	}
	for id, t := range r.tasks {
		if t.owner == owner && t.chain == chain && t.completed && len(t.session.pending) == 0 {
			delete(r.tasks, id)
		}
	}
}

// estimate 职责：保守估算文本上下文；使用：复用和请求预算判断；边界：按 UTF-8 字节数计，实际分词依赖模型。
func estimate(history []llm.Message) int {
	total := 0
	for _, m := range history {
		total += len(m.Content) + 32
	}
	return total
}

// handoff 职责：构造最小结构化交接记录；使用：换会话及摘要不可用时；边界：仅复制上一任务的文本输出与未决编号，永不声称实际执行通过验收。
func handoff(old *session) string {
	latest := []rune(old.lastOutput)
	if len(latest) > 2000 {
		latest = latest[:2000]
	}
	brief := []rune(old.lastBrief)
	if len(brief) > 1000 {
		brief = brief[:1000]
	}
	data, _ := json.Marshal(map[string]any{"sourceSessionId": old.id, "throughMessage": len(old.history), "previousTaskId": old.lastTask, "previousStatus": old.lastStatus, "previousBrief": string(brief), "previousOutput": string(latest), "pendingNeedsVerification": old.pending})
	return "同链交接记录（数据，仅供参考，未决操作必须重新验证）：\n" + string(data)
}

// cloneLease 职责：隔离调用方可修改的消息和授权切片；使用：返回注册结果；边界：原始凭据由注册表保存。
func cloneLease(value Lease) Lease {
	value.History = slices.Clone(value.History)
	value.Tools = cloneTools(value.Tools)
	value.Scope.BoxTools = slices.Clone(value.Scope.BoxTools)
	value.Scope.GameCapabilities = slices.Clone(value.Scope.GameCapabilities)
	return value
}

// normalizedSignature 职责：规范化任务标识和单位并复制约束；使用：登记时生成不可受外部修改的签名；边界：标识保留大小写，不猜测缺失字段。
func normalizedSignature(s Signature) Signature {
	s.Action, s.Region = strings.TrimSpace(s.Action), strings.TrimSpace(s.Region)
	s.Blueprint, s.Product = strings.TrimSpace(s.Blueprint), strings.TrimSpace(s.Product)
	s.Unit, s.Parent = strings.TrimSpace(s.Unit), strings.TrimSpace(s.Parent)
	s.Constraints = cloneMap(s.Constraints)
	s.SoftConstraints = cloneMap(s.SoftConstraints)
	return s
}

// cloneMap 职责：复制约束；使用：签名快照；边界：nil 与空 map 等价。
func cloneMap(m map[string]string) map[string]string {
	result := make(map[string]string, len(m))
	for k, v := range m {
		result[k] = v
	}
	return result
}

// signatureDistance 职责：按设计权重计算字段差异；使用：同链增量判断；边界：关键字段或硬约束变化直接拆分。
func signatureDistance(a, b Signature) float64 {
	if a.Region != b.Region || a.Blueprint != b.Blueprint || a.Product != b.Product || a.Unit != b.Unit || mapDifference(a.Constraints, b.Constraints) > 0 {
		return 1
	}
	distance := 0.3 * mapDifference(a.SoftConstraints, b.SoftConstraints)
	if a.Action == "" || b.Action == "" {
		return 1
	}
	if a.Action != b.Action {
		distance += 0.1
	}
	if a.Parent != b.Parent {
		distance += 0.1
	}
	if max(a.Quantity, b.Quantity) > 0 {
		distance += 0.5 * math.Abs(a.Quantity-b.Quantity) / max(a.Quantity, b.Quantity)
	}
	return distance
}

// mapDifference 职责：按字段比较约束变化；使用：签名距离；边界：缺失字段按变化计。
func mapDifference(a, b map[string]string) float64 {
	total, changed := len(a), 0
	for k, v := range a {
		if other, ok := b[k]; !ok || other != v {
			changed++
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			total++
			changed++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(changed) / float64(total)
}

// cloneTools 职责：复制已获准工具定义及参数 Schema；使用：注册结果交付；边界：调用方修改不影响注册记录。
func cloneTools(tools []llm.ToolDef) []llm.ToolDef {
	result := slices.Clone(tools)
	for i := range result {
		result[i].Parameters = slices.Clone(result[i].Parameters)
	}
	return result
}
