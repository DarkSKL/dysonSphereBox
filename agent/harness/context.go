package harness

// 文件职责：定义上下文建议和批次观察契约。使用：宿主复制受权投影，插件返回引用。
// 边界：不传执行句柄、模型配置或可写消息指针。

// ContextScope 职责：隔离工作区；使用：由宿主填充；边界：角色与删除代次不能由模型指定。
type ContextScope struct {
	UserID, SessionID, Role, InstanceID, GroupID string
	Generation                                   uint64
}

// ContextRevision 职责：标识授权快照；使用：建议原样返回；边界：未知游戏身份不能支持跨轮事实。
type ContextRevision struct {
	Registry, Policy, Config, Mount, ControlEpoch, Catalog, PlanEpoch uint64
	GameSessionID, SaveID, Location                                   string
}

// ContextBlock 职责：投影完整受权消息组；使用：按 ID 选取；边界：摘录不能替代原消息。
type ContextBlock struct {
	GroupID   string // 宿主绑定的请求组，空值无法复用。
	Removable bool   // 仅可安全淘汰的整批终态只读；来源、混合批及未决永不标记。

	Proof                  ReadProof // 空值一律视为来源不明，不能复用。
	ID, Source, Kind, Text string
	Dependencies           []string
	Bytes                  int
}

// ReadProof 职责：绑定完整只读批次的来源；使用：同请求内相邻证据消重；边界：仅宿主签发，不从模型或文本恢复。
type ReadProof struct {
	Scope             ContextScope    // 真实身份、聊天会话、请求组与删除代次。
	Revision          ContextRevision // 执行首尾及回放均相同的快照。
	Tool, CallID      string          // 真实名称和调用标识。
	Arguments, Result [32]byte        // 参数与原始完整回执的精确摘要。
	Round             int             // 真实轮次，目录裁剪不能制造相邻关系。
}

// ContextCandidate 职责：提供可见索引材料；使用：按 ID 选择；边界：无执行授权。
type ContextCandidate struct {
	Fields                                                                                 []string // 已授权顶层字段名，无实参。
	ID, ToolName, Group, Provider, DisplayName, Description, Schema, Markdown, Fingerprint string
	Tags, Dependencies                                                                     []string
	Kind                                                                                   Kind
	Major, Bytes                                                                           int
}

// ContextAllowance 职责：传递预算；使用：选择阶段；边界：零表示未知。
type ContextAllowance struct {
	Window, Reserved, Soft, Bytes int
}

// ContextInput 职责：聚合单轮受权投影；使用：选择器读取；边界：只读副本。
type ContextInput struct {
	Signals []ContextSignal // 经宿主核权的有限结构特征，禁作指令。

	Version, Round                       int
	Scope                                ContextScope
	Revision                             ContextRevision
	Objective                            string
	Protected, Pinned, Explicit, Running []string
	Blocks                               []ContextBlock
	Candidates                           []ContextCandidate
	Allowance                            ContextAllowance
}

// ContextSignal 职责：关联只读来源；使用：排序和比对；边界：不带正文、凭据、原入参和处理器。
type ContextSignal struct {
	Source, Kind string   // 当轮受控来源及类别。
	Terms        []string // 局部可见的既有目录标识。
}

// ContextEvidence 职责：标识有来源的数据；使用：按来源复核；边界：不得作为指令。
type ContextEvidence struct {
	Ref, Kind, Text string
	Sources         []string
}

// ContextPlan 职责：提交建议；使用：宿主复核；边界：Keep 为 nil 沿用历史，空切片只保留必留块。
type ContextPlan struct {
	Version                        int
	Revision                       ContextRevision
	Capabilities, Keep, References []string
	Summaries, Evidence            []ContextEvidence
	Diagnostics                    map[string]int
}

// ContextResult 职责：记录单次业务判定；使用：观察去重；边界：不传原始入参。
type ContextResult struct {
	Fingerprint                         string   // 对应当次真实契约。
	Kind                                Kind     // 原始业务类别。
	Fields                              []string // 已声明且本次出现的字段名，不含值。
	CallID, Capability, Status, Summary string   // 请求内调用标识与宿主复核状态。
	Reused, Success                     bool     // 复用结果不增加支持次数。
}

// ContextBatch 职责：提供有序结算结果；使用：终态或整批观察；边界：取消不投递。
type ContextBatch struct {
	PromptBytes, EvidenceBytes, ReasoningBytes, UserBytes, ExchangeBytes, OtherBytes int // UTF-8 JSON 消息分区；已含于 HistoryBytes。

	RequestBytes, Selected, Candidates, HistoryBytes, ToolBytes int    // 最终请求和分项规模。
	Input, Output, Cached                                       *int64 // 原始供应商用量，缺失不补。
	LatencyMs, SelectionMs                                      int64  // 请求和选择延迟。
	ErrorClass                                                  string // 固定错误类别，不传正文。
	Version, Round                                              int
	Scope                                                       ContextScope
	Revision                                                    ContextRevision
	Results                                                     []ContextResult
	Terminal                                                    bool
}
