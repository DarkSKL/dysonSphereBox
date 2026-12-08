package planet

// 职责：同一实际锚点的独立制造块复用已通过的静态原版检查。
// 使用：模块落在模板原生纬行之外时；边界：当前存量、施工占地和地形经同一个原版落位检查复核。

import (
	"context"
	"sync"
	"sync/atomic"

	"DysonSphereBox/helper/blueprint"
)

// offAnchorScope 固定本次独立模板试摆所属存档；使用：避免普通工区或无快照的输入借用凭证。
type offAnchorScope struct {
	proofs   *offAnchorProofs
	snapshot string
	tick     int64
}

// offAnchorKey 封存静态编码和原版几何的输入；边界：原模板文档的 Areas 和 Buildings 均为不可变。
type offAnchorKey struct {
	planet, tick                int64
	snapshot, gameVersion, name string
	first                       *blueprint.Building
	area                        *blueprint.Area
	buildings, areas, primary   int
	at                          Position
}

// offAnchorProofs 保存任务内完整 Build 成功过的有限锚点，不保留压缩串或复制后的实体。
type offAnchorProofs struct {
	mu   sync.Mutex
	keys map[offAnchorKey]struct{}
	hits atomic.Int64
}

// offAnchorProofLimit 以项数限制静态校验证据；命中不改变原候选顺序。
const offAnchorProofLimit = 4096

// verify 始终复查当前占地；相同模板及锚点曾通过 Build 时，区域、连接、原版静态几何与编码已经证明。
func (scope offAnchorScope) verify(ctx context.Context, request Request, doc blueprint.Document, at Position) error {
	return scope.verifyAfterPlacement(ctx, request, doc, at, false)
}

// verifyAfterPlacement 只在调用栈已完成同一前缀及严格地形检查时复用动态结果。
func (scope offAnchorScope) verifyAfterPlacement(ctx context.Context, request Request, doc blueprint.Document, at Position, placementVerified bool) error {
	if scope.proofs == nil || scope.snapshot == "" || request.Gas || request.Foundation != "" ||
		len(doc.Buildings) != len(request.Objects) || len(doc.Buildings) == 0 || len(doc.Areas) == 0 {
		_, err := buildPlanet(ctx, request, placementVerified)
		return err
	}
	cache := scope.proofs
	key := offAnchorKey{
		planet: request.PlanetID, tick: scope.tick, snapshot: scope.snapshot,
		gameVersion: request.GameVersion, name: request.Name, first: &doc.Buildings[0], area: &doc.Areas[0],
		buildings: len(doc.Buildings), areas: len(doc.Areas), primary: int(doc.PrimaryAreaIndex), at: at,
	}
	cache.mu.Lock()
	_, proven := cache.keys[key]
	cache.mu.Unlock()
	if proven {
		if err := ctx.Err(); err != nil {
			return err
		}
		if placementVerified {
			cache.hits.Add(1)
			return nil
		}
		records := make([]blueprint.Building, len(request.Objects))
		for i, obj := range request.Objects {
			// validatePlacement 只读取这些记录的原型、模型和重排后的编号，真实位置与参数仍来自当前 Objects。
			records[i] = blueprint.Building{ItemID: obj.Building.ItemID, ModelIndex: obj.Building.ModelIndex, Index: int32(i)}
		}
		cache.hits.Add(1)
		return validatePlacement(ctx, request, records)
	}
	if _, err := buildPlanet(ctx, request, placementVerified); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cache.mu.Lock()
	if len(cache.keys) < offAnchorProofLimit {
		if cache.keys == nil {
			cache.keys = make(map[offAnchorKey]struct{})
		}
		cache.keys[key] = struct{}{}
	}
	cache.mu.Unlock()
	return nil
}
