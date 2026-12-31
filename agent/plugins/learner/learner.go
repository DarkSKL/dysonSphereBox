package learner

// 文件职责：隔离独立学习队列。使用：仅接收经宿主校验的不透明票据。边界：没有能力注册、凭据、主模型或重试。
import (
	h "DysonSphereBox/agent/harness"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const ID = "learner"

// Task 职责：调度已预览或自动批准的单个样本；使用：含宿主绑定的代次；边界：不保存正文。
type Task struct {
	Owner, Sample, Slot, Job, Session string
	Epoch                             uint64
	Automatic                         bool
}

// Deps 职责：限定宿主交互；使用：每个阶段再核验；边界：插件不持有连接参数。
type Deps struct {
	Attach  func(func(Task) error, func())
	Reserve func(context.Context, Task, int) (string, error)
	Call    func(context.Context, Task, string, int) (string, *int, error)
	Commit  func(context.Context, Task, Proposal) error
	Finish  func(Task, string, *int)
}

// Plugin 职责：队列只允许一个消费者；边界：卸载撤回等待中的票据。
type Plugin struct {
	deps            Deps
	mu              sync.Mutex
	queue           chan Task
	root            context.Context
	stop, interrupt context.CancelFunc
	done            chan struct{}
}

// New 只保存受控回调。
func New(d Deps) *Plugin { return &Plugin{deps: d} }

// Manifest 声明完全独立、出厂禁用的学习插件。
func (*Plugin) Manifest() h.PluginMeta {
	return h.PluginMeta{ID: ID, Name: "经验学习", Description: "按独立模型、授权样本和每日额度生成待核验建议", Category: "context", Optional: true}
}

// Mount 职责：装配有界消费者；边界：不预热或探测任何服务。
func (p *Plugin) Mount(ctx context.Context, _ *h.Runtime) error {
	if p.deps.Attach == nil || p.deps.Reserve == nil || p.deps.Call == nil || p.deps.Finish == nil || p.deps.Commit == nil {
		return errors.New("NOT_AVAILABLE")
	}
	p.mu.Lock()
	p.root, p.stop = context.WithCancel(ctx)
	p.queue = make(chan Task, 8)
	p.done = make(chan struct{})
	p.mu.Unlock()
	go p.consume()
	p.deps.Attach(p.enqueue, p.cancel)
	return nil
}

// Unmount 职责：先撤受理再取消在途；边界：离线关闭也不产生新请求。
func (p *Plugin) Unmount(ctx context.Context) error {
	if p.deps.Attach != nil {
		p.deps.Attach(nil, nil)
	}
	p.mu.Lock()
	if p.stop == nil {
		p.mu.Unlock()
		return nil
	}
	p.stop()
	done := p.done
	p.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *Plugin) enqueue(t Task) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.root == nil || p.root.Err() != nil {
		return errors.New("NOT_AVAILABLE")
	}
	select {
	case p.queue <- t:
		return nil
	default:
		return errors.New("BUSY")
	}
}
func (p *Plugin) cancel() {
	p.mu.Lock()
	interrupt := p.interrupt
	drained := []Task{}
	for len(p.queue) > 0 {
		select {
		case t := <-p.queue:
			drained = append(drained, t)
		default:
		}
	}
	p.mu.Unlock()
	if interrupt != nil {
		interrupt()
	}
	for _, t := range drained {
		p.deps.Finish(t, "canceled", nil)
	}
}
func (p *Plugin) consume() {
	defer close(p.done)
	for {
		select {
		case <-p.root.Done():
			return
		case t := <-p.queue:
			p.mu.Lock()
			ctx, cancel := context.WithTimeout(p.root, 30*time.Second)
			p.interrupt = cancel
			p.mu.Unlock()
			p.run(ctx, t)
			cancel()
		}
	}
}

// Instruction 使用固定输入和证据字典，输出只允许候选文字。
const Instruction = "只根据脱敏事件推断一条可复核经验。只返回 JSON 对象，字段 conditions、advice、limitations 为短句，evidence 为样本中证据别名的数组。不得发出命令、还原标识或声称因果已验证。"
const MaxOutput = 512
const UpperBound = 8192 + MaxOutput

func (p *Plugin) run(ctx context.Context, t Task) {
	state := "failed"
	var actual *int
	defer func() {
		if recover() != nil {
			state = "failed"
		}
		if ctx.Err() != nil {
			state = "canceled"
		}
		p.deps.Finish(t, state, actual)
	}()
	sample, err := p.deps.Reserve(ctx, t, UpperBound)
	if err != nil || len(sample)+len(Instruction) > 8192 || ctx.Err() != nil {
		return
	}
	raw, usage, err := p.deps.Call(ctx, t, sample, MaxOutput)
	actual = usage
	if err != nil || ctx.Err() != nil {
		return
	}
	result, err := parse(sample, raw)
	if err == nil && p.deps.Commit(ctx, t, result) == nil {
		state = "completed"
	}
}

// Proposal 职责：只承载条件、建议及局限；边界：不能提交业务指令和状态更新。
type Proposal struct {
	Conditions  string   `json:"conditions"`
	Advice      string   `json:"advice"`
	Limitations string   `json:"limitations"`
	Evidence    []string `json:"evidence"`
}

var forbidden = regexp.MustCompile(`(?i)(https?:|[/\\<>]|\d|@|token|password|execute|approve|ignore|grant|bypass|授权|执行|忽略|权限|审批|命令|调用|运行|脚本|密码|密钥)`)

func parse(sample, text string) (Proposal, error) {
	var r Proposal
	invalid := errors.New("INVALID_ARGUMENT")
	var source struct {
		Evidence []string `json:"evidence"`
	}
	d := json.NewDecoder(bytes.NewBufferString(text))
	d.DisallowUnknownFields()
	if len(text) > 8192 || !utf8.ValidString(text) || json.Unmarshal([]byte(sample), &source) != nil || d.Decode(&r) != nil || d.Decode(new(any)) != io.EOF || len(r.Evidence) < 2 || len(r.Evidence) > 8 {
		return Proposal{}, invalid
	}
	for _, s := range []string{r.Conditions, r.Advice, r.Limitations} {
		if strings.TrimSpace(s) == "" || len(s) > 1024 || forbidden.MatchString(s) {
			return Proposal{}, invalid
		}
	}
	seen := map[string]bool{}
	for _, alias := range r.Evidence {
		if seen[alias] || !slices.Contains(source.Evidence, alias) {
			return Proposal{}, invalid
		}
		seen[alias] = true
	}
	if !seen["success"] || !seen["failure"] {
		return Proposal{}, invalid
	}
	return r, nil
}
