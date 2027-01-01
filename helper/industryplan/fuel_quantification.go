package industryplan

// 文件职责：复用一次分工搜索中完全相同的燃料量化和生产切块。
// 使用：planOnce 完成配方和采矿设置调整后创建。边界：每个候选仍独立核查矿源和施工。

import (
	"context"
	"encoding/binary"
	"math"
	"slices"

	"DysonSphereBox/helper/quant"
)

type unitFuelQuantifierKey struct{}

// fuelQuantCacheSize 职责：限制保留的生产图数量；使用：超过时淘汰最早写入项；边界：只影响重算次数。
const fuelQuantCacheSize = 16

// fuelQuantifier 职责：复用同一用户目标、设备、配方及解锁条件下的只读结果；使用：每轮串行分工；边界：改量化配置须另建实例。
type fuelQuantifier struct {
	extraInspected int // 自动选源失败后为燃料实际补查的星球数，不含缓存命中。
	request        quant.Request
	ratedBlocks    bool
	entries        map[string]fuelQuantResult
	order          []string
	unitQuotes     map[int]fuelEstimate
	geometry       []*candidateGeometry
}

// unitQuote 复用本轮固定配方中 1 件/分燃料的静态量化，不缓存取消或失败。
func (f *fuelQuantifier) unitQuote(ctx context.Context, item int) fuelEstimate {
	if err := ctx.Err(); err != nil {
		return fuelEstimate{err: err}
	}
	if quote, found := f.unitQuotes[item]; found {
		return quote
	}
	quote := estimateUnitFuel(ctx, f.request, item)
	if err := ctx.Err(); err != nil {
		return fuelEstimate{err: err}
	}
	if quote.err == nil {
		if f.unitQuotes == nil {
			f.unitQuotes = make(map[int]fuelEstimate)
		}
		f.unitQuotes[item] = quote
	}
	return quote
}

// fuelQuantResult 职责：保留矿源核查和施工分工各自使用的量化视图；使用：按顺序传入原调用点；边界：两份结果均只读。
type fuelQuantResult struct {
	unsplit quant.Result
	split   quant.Result
}

// resolve 职责：按辅助目标的原序和精确速率复用量化；使用：每轮燃料或透镜供给变化时；边界：矿源检查每次照常执行，失败和取消不缓存。
// 逻辑流：1. 查同输入的量化 => 2. 按当前候选核查矿源 => 3. 读取或生成生产切块。
func (f *fuelQuantifier) resolve(ctx context.Context, needs []quant.ItemRate, resources func(quant.Result) error) (quant.Result, error) {
	if err := ctx.Err(); err != nil {
		return quant.Result{}, err
	}
	encoded := make([]byte, 0, len(needs)*16)
	for _, need := range needs {
		encoded = binary.LittleEndian.AppendUint64(encoded, uint64(need.ItemID))
		encoded = binary.LittleEndian.AppendUint64(encoded, math.Float64bits(need.RatePerMinute))
	}
	key := string(encoded)
	entry, cached := f.entries[key]
	if !cached {
		q := f.request
		q.Targets = slices.Clone(q.Targets)
		// 发电和透镜是产线自用量。闭合后的实际副产物可加工，包括为新增工序供电时产生的余料。
		for _, need := range needs {
			q.Targets = append(q.Targets, quant.Target{ItemID: need.ItemID, RatePerMinute: need.RatePerMinute})
		}
		var err error
		entry.unsplit, err = quant.SolveForIndustry(ctx, q)
		if err != nil {
			return quant.Result{}, err
		}
	}
	if err := resources(entry.unsplit); err != nil {
		return quant.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return quant.Result{}, err
	}
	if cached {
		return entry.split, nil
	}
	split, err := splitFactoryProductions(ctx, entry.unsplit, f.ratedBlocks)
	if err != nil {
		return quant.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return quant.Result{}, err
	}
	if f.entries == nil {
		f.entries = make(map[string]fuelQuantResult, fuelQuantCacheSize)
	}
	if len(f.order) == fuelQuantCacheSize {
		delete(f.entries, f.order[0])
		copy(f.order, f.order[1:])
		f.order = f.order[:len(f.order)-1]
	}
	entry.split = split
	f.entries[key] = entry
	f.order = append(f.order, key)
	return split, nil
}
