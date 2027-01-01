package industryworkspace

// 文件职责：在当前选档会话内保存一份成功充分开发的重算提示。
// 使用：同一有效订单的热启动；边界：不返回旧报告或旧包，仍经新任务的规划和施工。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"

	"DysonSphereBox/helper/industryplan"
)

type constructionWarmEntry struct {
	key  [sha256.Size]byte
	hint *industryplan.DevelopmentWarmHint
}

type constructionWarmCache struct {
	mu    sync.Mutex
	entry constructionWarmEntry
}

func (cache *constructionWarmCache) load(key [sha256.Size]byte) *industryplan.DevelopmentWarmHint {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entry.key == key {
		return cache.entry.hint
	}
	return nil
}

func (cache *constructionWarmCache) store(entry constructionWarmEntry) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.entry = entry
}

// warmDevelopmentKey 仅对完全一致的充分开发请求、快照、冻结 tick 和游戏版本复用试排提示。
func warmDevelopmentKey(req Request, selection Selection) (key [sha256.Size]byte, ok bool) {
	if !req.Planning.DevelopFully || selection.SnapshotID == "" || req.SnapshotID != selection.SnapshotID {
		return key, false
	}
	state, err := json.Marshal(struct {
		Request Request
		Tick    int64
		Version string
	}{req, selection.Tick, selection.GameVersion})
	if err != nil {
		return key, false
	}
	return sha256.Sum256(state), true
}

// withWarmDevelopment 查同快照同有效选项的一个提示。普通小单不读取也不覆盖充分开发的提示。
func (task *ConstructionTask) withWarmDevelopment(ctx context.Context, req Request, selection Selection) (context.Context, func(*Bundle)) {
	ignore := func(*Bundle) {}
	if task == nil || task.session == nil || ctx.Err() != nil {
		return ctx, ignore
	}
	key, ok := warmDevelopmentKey(req, selection)
	if !ok {
		return ctx, ignore
	}
	ctx, result := industryplan.WithDevelopmentWarmHint(ctx, task.session.development.load(key))
	return ctx, func(book *Bundle) {
		if ctx.Err() != nil || !book.Report.Exportable || !book.Plan.Verified ||
			book.Plan.Development == nil || !book.Plan.Development.Completed {
			return
		}
		if hint := result(); hint != nil {
			task.development = constructionWarmEntry{key: key, hint: hint}
		}
	}
}
