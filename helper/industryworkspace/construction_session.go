package industryworkspace

// 文件职责：保留同一已选快照中已通过整单验收的逐星实物。使用：工作区原验证器。边界：不替代分工、矿源预检或导出。
import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/json"
	"runtime"
	"sync"
	"sync/atomic"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
)

const constructionSessionBytes = 64 << 20
const constructionSessionEntries = 96

type constructionKey [sha256.Size]byte
type constructionEntry struct {
	key     constructionKey
	encoded []byte
}

type constructionCache struct {
	mu      sync.Mutex
	order   list.List
	entries map[constructionKey]*list.Element
	bytes   int
}

func (c *constructionCache) load(key constructionKey) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[key]
	if e == nil {
		return nil
	}
	c.order.MoveToBack(e)
	return e.Value.(constructionEntry).encoded
}

func (c *constructionCache) store(key constructionKey, encoded []byte) {
	if len(encoded) == 0 || len(encoded) > constructionSessionBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[constructionKey]*list.Element)
	}
	if e := c.entries[key]; e != nil {
		c.order.MoveToBack(e)
		return
	}
	for c.bytes+len(encoded) > constructionSessionBytes || c.order.Len() >= constructionSessionEntries {
		old := c.order.Remove(c.order.Front()).(constructionEntry)
		c.bytes -= len(old.encoded)
		delete(c.entries, old.key)
	}
	c.entries[key] = c.order.PushBack(constructionEntry{key, encoded})
	c.bytes += len(encoded)
}

// ConstructionSession 职责：持有选档内的已验实物。使用：成功选档时创建。边界：换档释放。
type ConstructionSession struct {
	committed constructionCache
}

type constructionTaskKey struct{}

// ConstructionTask 职责：在单次订单中暂存已核验实物。使用：任务结束成功后提交。边界：取消和未验证整单均丢弃。
type ConstructionTask struct {
	session *ConstructionSession
	pending constructionCache
	hits    atomic.Int64
}

// WithConstructionTask 给逐星验证器注入订单私有的待提交缓存。
func WithConstructionTask(ctx context.Context, session *ConstructionSession) (context.Context, *ConstructionTask) {
	task := &ConstructionTask{session: session}
	return context.WithValue(ctx, constructionTaskKey{}, task), task
}

// Commit 只发布已经通过工作区验证的成功订单中的逐星回执。
func (task *ConstructionTask) Commit(ctx context.Context) {
	if task.session == nil || ctx.Err() != nil {
		return
	}
	task.pending.mu.Lock()
	defer task.pending.mu.Unlock()
	for e := task.pending.order.Front(); e != nil; e = e.Next() {
		entry := e.Value.(constructionEntry)
		task.session.committed.store(entry.key, entry.encoded)
	}
}

// Hits 报告此次订单跨单复用的逐星施工次数。
func (task *ConstructionTask) Hits() int64 { return task.hits.Load() }

// siteConstructionKey 包括快照、本星完整合同、所有建造选项以及 JSON 默认不输出的搜索控制。
func siteConstructionKey(selection Selection, input planet.ProductionRequest) (constructionKey, bool) {
	if selection.SnapshotID == "" || input.Resources.SHA256 != selection.SnapshotID || input.Resources.Tick != selection.Tick {
		return constructionKey{}, false
	}
	plan := input.Plan
	data, err := json.Marshal(struct {
		Snapshot                                     string
		Tick                                         int64
		Plan                                         industryplan.PlanetPlan
		Options                                      planet.ProductionOptions
		BlockIDs                                     []string
		CanRelocate, SinglePlanet, CenterRegionsOnly bool
		DeferFactoryFallback, RetryFactoryTemplates  bool
		Workers                                      int
	}{selection.SnapshotID, selection.Tick, plan, input.Options, plan.BlockIDs,
		plan.CanRelocate, plan.SinglePlanet, plan.CenterRegionsOnly, plan.DeferFactoryFallback, plan.RetryFactoryTemplates, runtime.GOMAXPROCS(0)})
	if err != nil {
		return constructionKey{}, false
	}
	return sha256.Sum256(data), true
}

// load 从不可改写的序列化回执构造订单自己拥有的实物，；规划器仍对账端口和供电。
func (task *ConstructionTask) load(ctx context.Context, key constructionKey) (planet.ProductionResult, bool) {
	var built planet.ProductionResult
	if task == nil || task.session == nil || ctx.Err() != nil {
		return built, false
	}
	encoded := task.session.committed.load(key)
	if len(encoded) == 0 || json.Unmarshal(encoded, &built) != nil || built.Blueprint == "" || ctx.Err() != nil {
		return planet.ProductionResult{}, false
	}
	if p := built.Actual.Power; p != nil && p.RequiredMW > p.PowerMW+p.ExternalGridMW+1e-6 {
		return planet.ProductionResult{}, false
	}
	task.hits.Add(1)
	return built, true
}

func (task *ConstructionTask) remember(ctx context.Context, key constructionKey, built planet.ProductionResult) {
	if task == nil || task.session == nil || ctx.Err() != nil || built.Blueprint == "" {
		return
	}
	encoded, err := json.Marshal(built)
	if err == nil && ctx.Err() == nil {
		task.pending.store(key, encoded)
	}
}
