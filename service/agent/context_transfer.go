package agent

// 文件职责：主窗 Markdown 迁移的授权、短期凭据和原生选框。使用：先预览，再原参确认。
// 边界：前端不接触路径，确认只消费宿主冻结的内容，不提供工具或外窗入口。

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ContextTransferRequest 只允许主窗给出方向、分类、条目标识和前次预览凭据。
type ContextTransferRequest struct {
	Direction    string   `json:"direction"`
	Kind         string   `json:"kind"`
	IDs          []string `json:"ids"`
	PreviewToken string   `json:"previewToken"`
}

// ContextTransferResult 只返回纯文本和数量。拒绝原因不得携带真实文件名、数据库错误或系统路径。
type ContextTransferResult struct {
	PreviewToken string   `json:"previewToken"`
	Preview      string   `json:"preview"`
	Count        int      `json:"count"`
	Skipped      int      `json:"skipped"`
	Reasons      []string `json:"reasons"`
}

// transferScope 绑定一次授权，插件重新加载和策略变动也要求重新预览。
type transferScope struct {
	service                         *AgentService
	owner                           string
	policy, registry, config, epoch uint64
}

// transferPlan 仅在本进程保留；存储原始选择的快照，禁止再次解析前端正文。
type transferPlan struct {
	request  ContextTransferRequest
	result   ContextTransferResult
	scope    transferScope
	deadline time.Time
	files    []transferFile
	versions []uint64
}

// transferCache 限制全局同时只有一份预览，切换窗口重新选择会让旧令牌失效。
type transferCache struct {
	sync.Mutex
	current *transferPlan
}

var contextPreviews transferCache

// publish 职责：选择结束后签发随机令牌，过期主动释放正文。
func (c *transferCache) publish(p *transferPlan) {
	c.Lock()
	defer c.Unlock()
	p.deadline = time.Now().Add(2 * time.Minute)
	p.result.PreviewToken = uuid.NewString()
	c.current = p
	time.AfterFunc(2*time.Minute, c.expire)
}

// expire 职责：旧定时器不能清除后续预览。
func (c *transferCache) expire() {
	c.Lock()
	defer c.Unlock()
	if c.current != nil && !time.Now().Before(c.current.deadline) {
		c.current = nil
	}
}

// take 职责：命中的凭据即刻销毁，即使后续校验或操作失败也不可重用。
func (c *transferCache) take(input ContextTransferRequest) (*transferPlan, error) {
	c.Lock()
	defer c.Unlock()
	p := c.current
	if p == nil || input.PreviewToken == "" || p.result.PreviewToken != input.PreviewToken {
		return nil, store.Unavailable
	}
	c.current = nil
	if !time.Now().Before(p.deadline) || input.Kind != p.request.Kind || input.Direction != p.request.Direction || !slices.Equal(input.IDs, p.request.IDs) {
		return nil, store.Conflict
	}
	return p, nil
}

// validate 职责：每批最多二十个唯一标识，导入不得附带目标行。
func (q ContextTransferRequest) validate() error {
	if q.Kind != "experience" && q.Kind != "knowledge" || len(q.IDs) > 20 || len(q.PreviewToken) > 64 {
		return store.Invalid
	}
	if q.Direction == "import" && len(q.IDs) == 0 {
		return nil
	}
	if q.Direction != "export" || len(q.IDs) == 0 {
		return store.Invalid
	}
	seen := make(map[string]bool)
	for _, id := range q.IDs {
		if len(id) == 0 || len(id) > 128 || seen[id] {
			return store.Invalid
		}
		seen[id] = true
	}
	return nil
}

// choose 职责：只使用主窗宿主的文件选择范围。边界：不采用网页输入路径或默认覆盖。
func (p *transferPlan) choose() ([]string, error) {
	ctx := core.GLOBAL.RuntimeContext
	if ctx == nil || ctx.Err() != nil || ctx.Value("frontend") == nil {
		return nil, store.Unavailable
	}
	filters := []runtime.FileFilter{{DisplayName: "Markdown (*.md)", Pattern: "*.md"}}
	if p.request.Direction == "import" {
		return runtime.OpenMultipleFilesDialog(ctx, runtime.OpenDialogOptions{Title: "选择本地 Markdown 文件", Filters: filters})
	}
	path, err := runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{Title: "选择新的 Markdown 文件（不能覆盖）", DefaultFilename: "context.md", Filters: filters})
	if path == "" {
		return nil, err
	}
	return []string{path}, err
}

// transferAccess 职责：先核实身份，再检查相应持久化授权。停用时的本地查阅权不能替代文件授权。
func (s *AgentService) transferAccess(kind string) (store.ContextStore, transferScope, error) {
	ctx, cancel := store.ContextTimeout()
	defer cancel()
	db, err := s.contextStore(ctx)
	if err != nil || s.configBusy.Load() || db.Owner == "" || db.Owner == "local" || !s.contextAllowed(db.Owner, kind, true) {
		return store.ContextStore{}, transferScope{}, store.Unavailable
	}
	scope := transferScope{
		service: s, owner: db.Owner, policy: s.permissionVersion.Load(), registry: s.contextView("").Version,
		config: core.ConfigRevision(), epoch: s.contextHost.epoch.Load(),
	}
	return db, scope, nil
}

// validCommit 职责：扣除本次写入前的主动失效，仍拒绝会话、身份、权限和配置的其他变化。
func (scope transferScope) validCommit() bool {
	s := scope.service
	owner, ok := s.gatewayUserID()
	return ok && owner == scope.owner && s.contextHost.epoch.Load() == scope.epoch+1 &&
		s.permissionVersion.Load() == scope.policy && core.ConfigRevision() == scope.config && !s.configBusy.Load()
}

// TransferContextEntries 职责：分离用户等待和限时处理；使用：空令牌请求预览，原参确认一次。
// 边界：权限、版本或源文件变动必须重新预览，任何系统错误均收敛到固定错误码。
func (s *AgentService) TransferContextEntries(input ContextTransferRequest) (out ContextTransferResult, err error) {
	if err = input.validate(); err != nil {
		return out, err
	}
	var plan *transferPlan
	if input.PreviewToken != "" {
		plan, err = contextPreviews.take(input)
		if err != nil {
			return out, err
		}
	}
	_, scope, err := s.transferAccess(input.Kind)
	if err != nil {
		return out, err
	}
	if plan == nil {
		plan = &transferPlan{request: input, scope: scope, result: ContextTransferResult{Reasons: []string{}}}
		plan.request.IDs = slices.Clone(input.IDs)
		paths, e := plan.choose()
		if e != nil {
			return out, store.Unavailable
		}
		if len(paths) == 0 {
			return out, errors.New("CANCELED")
		}
		if len(paths) > 20 {
			return out, store.Invalid
		}
		for _, path := range paths {
			plan.files = append(plan.files, transferFile{path: path})
		}
	} else if plan.scope != scope {
		return out, store.Conflict
	}
	return plan.execute(input.PreviewToken != "")
}

// execute 职责：回到应用后复核身份。只允许短事务，文件选择不占用数据库连接。
func (p *transferPlan) execute(confirm bool) (out ContextTransferResult, err error) {
	if confirm {
		if !p.scope.service.contextHost.change.TryLock() {
			return out, store.Busy
		}
		defer p.scope.service.contextHost.change.Unlock()
	}
	db, scope, err := p.scope.service.transferAccess(p.request.Kind)
	if err != nil || scope != p.scope {
		return out, store.Conflict
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db.DB = db.DB.WithContext(ctx)
	if p.request.Direction == "import" {
		err = p.importFiles(db, confirm)
	} else {
		err = p.exportFile(db, confirm)
	}
	if err != nil {
		if ctx.Err() != nil {
			return out, errors.New("TIMEOUT")
		}
		if errors.Is(err, store.Conflict) || errors.Is(err, store.Invalid) || errors.Is(err, store.Unavailable) {
			return out, err
		}
		return out, errors.New("STORE_ERROR")
	}
	if !confirm {
		if p.result.Reasons == nil {
			p.result.Reasons = []string{}
		}
		if !p.authorized() {
			return out, store.Unavailable
		}
		if p.result.Count > 0 {
			contextPreviews.publish(p)
		}
		return p.result, nil
	}
	// 导入会主动撤销旧代次，提交后仅复核身份，避免把已经完成的事务误报为失败。
	owner, valid := p.scope.service.gatewayUserID()
	if !valid || owner != p.scope.owner {
		return out, store.Unavailable
	}
	return ContextTransferResult{Count: p.result.Count, Skipped: p.result.Skipped, Reasons: p.result.Reasons}, nil
}

// authorized 职责：跨文件操作后再次核实身份和权限，不向切换后的账号回显内容。
func (p *transferPlan) authorized() bool {
	_, scope, err := p.scope.service.transferAccess(p.request.Kind)
	return err == nil && scope == p.scope
}
