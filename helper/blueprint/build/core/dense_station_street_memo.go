package build

// 文件职责：复用同一请求内直连、配送器和物流塔街道已验收的本地装配。
// 使用：独立厂区候选建立街道核心及附件；边界：厂界、全场落位、路由及最终规则均执行原流程。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math/big"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/candidates"
	"DysonSphereBox/helper/quant"
)

// denseStreetTrial 职责：保存独立局部街道或已穷尽的接缝试验；使用：同一请求内剪除重复相位；边界：不接收中断、预算或其它失败。
type denseStreetTrial struct {
	// street 职责：封存已验收的局部装配；使用：复制给每一候选；边界：调用方不持有原图。
	street *denseStreet
	// seam 职责：保存所有相位均失败时的值快照；使用：复原与直接试摆相同的错误；边界：不共享可写错误指针。
	seam blueprint.Error
}

// denseStreetInputs 职责：记录本地参考街道的物理输入；使用：请求内比较；
// 边界：喷涂和监测由原路径装配，厂区换位与输入匹配发生在街道装配之后。
type denseStreetInputs struct {
	// Mode 职责：区分实际布局模式；使用：请求内结构键；边界：局部线体能力不代表连接器一致。
	Mode int
	// Packing 职责：标识本候选几何开关；使用：分离装配约束；边界：与末端实际位置无关。
	Packing ProductionPackingOptions
	// Ground 职责：区分地面轨与高架轨；使用：约束共享范围；边界：不跨承载方式复用。
	Ground, GroundTracks                      bool
	Production                                quant.Production
	Facts                                     *quant.ProductionFacts
	ExpectedInputs, ExpectedOutputs           map[int]*big.Rat
	Recipe                                    quant.Recipe
	Settings                                  Setting
	Counts                                    []int
	Owner, Groups                             int
	Clearance                                 float64
	HasClearance                              bool
	Zone                                      string
	Polar, Footprints, StackFields            bool
	SeparateBelts, ConnectedRoutes, Quadrants bool
}

// memoDenseStreet 职责：合并相同物理输入的在途试摆，向每个叶返回独占实体图；
// 使用：短带换位与原搜索共享街道子装配；边界：仅保留成功及确定已穷尽的接缝结果，取消与其它失败不保留，完整终检继续独立执行。
func (b *builder) memoDenseStreet(ctx context.Context, p productionLine, r quant.Recipe, counts []int, groups int) (*denseStreet, error) {
	work := func() (*denseStreet, error) { return b.buildDenseStreetRows(ctx, p, r, counts, groups) }
	if ctx == nil {
		return work()
	}
	registry, _ := ctx.Value(candidateRegistryKey{}).(*candidateRegistry)
	if registry == nil || b.policy == nil || b.policy.density != densityDense ||
		p.IncreasePoints != 0 || b.setting.EnableFlowMonitor || len(r.Results) != 1 ||
		p.MachineCount > 128 {
		return work()
	}
	memo := registry.stationStreets
	switch b.policy.mode {
	case 1:
		if (p.MachineType != 1 && p.MachineType != 2) || len(r.Items) < 1 || len(r.Items) > 2 {
			return work()
		}
		memo = registry.connectedStreets
	case 2:
		memo = registry.distributorStreets
	case 3, 4:
		if len(r.Items) != 1 {
			return work()
		}
	default:
		return work()
	}
	if _, bulk := stationBulkProcessPlanFrom(ctx); bulk {
		return work()
	}
	zone, _ := ctx.Value(densityLatitudeKey{}).(string)
	clearance, hasClearance := ctx.Value(denseStreetFoldClearanceKey{}).(float64)
	polar, _ := ctx.Value(densityPolarRootKey{}).(bool)
	footprints, _ := ctx.Value(densityPrototypeFootprintKey{}).(bool)
	_, quadrants := ctx.Value(quadrantPlanKey{}).(*quadrantPlan)
	if b.policy.mode != 2 && b.policy.mode != 3 && !polar && p.MachineType != 4 && (p.MachineType != 2 || len(r.Items) != 2) {
		zone = ""
	}
	// 工作街道的局部适配器固定反向出货、低轨接头和断电。原生根/区域决定共轨与实物盒。
	groundTracks, _ := ctx.Value(denseGroundTracksKey{}).(bool)
	inputs := denseStreetInputs{
		GroundTracks: groundTracks, Mode: b.policy.mode, Packing: productionPackingOptions(ctx), Ground: b.policy.usesGroundRows(),
		Production: p.Production, Facts: p.facts, ExpectedInputs: p.netInputs, ExpectedOutputs: p.netOutputs,
		Recipe: r, Settings: b.setting, Counts: counts, Owner: b.owner, Groups: groups,
		Clearance: clearance, HasClearance: hasClearance, Zone: zone,
		Polar: polar, Footprints: footprints,
		StackFields: stackFieldsEnabled(ctx), SeparateBelts: b.policy.separateBelts,
		ConnectedRoutes: b.policy.logistics.validateConnectedRoutes, Quadrants: quadrants,
	}
	state, err := json.Marshal(inputs)
	if err != nil {
		return work()
	}
	return resolveDenseStreetTrial(ctx, memo, sha256.Sum256(state), work)
}

// resolveDenseStreetTrial 职责：复用完整装配及穷尽相位后的确定结论；使用：仅传入同一请求中物理输入完全相同的本地试摆；边界：失败错误按值复制，外部取消、预算、验收等错误不缓存。
func resolveDenseStreetTrial(ctx context.Context, memo *candidates.Memo[denseStreetTrial], key [32]byte, work func() (*denseStreet, error)) (*denseStreet, error) {
	result, err := memo.DoRetaining(ctx, key, func() (denseStreetTrial, error) {
		candidate, err := work()
		if ctx.Err() != nil {
			return denseStreetTrial{}, ctx.Err()
		}
		if e, ok := err.(*blueprint.Error); ok && e.Code == "GEN_E_DENSITY_STREET_SEAM" {
			return denseStreetTrial{seam: *e}, nil
		}
		return denseStreetTrial{street: candidate}, err
	}, func(r denseStreetTrial) bool {
		return r.seam.Code != "" || r.street != nil && len(r.street.all) <= 2048
	})
	if err != nil {
		return nil, err
	}
	if result.seam.Code != "" {
		return nil, &result.seam
	}
	return copyDenseStreet(result.street), nil
}

// copyDenseStreet 职责：复制街道的实体及端口关系；使用：从封闭子装配进入可写全厂装配；
// 边界：共享身份仅限同一候选内，任何候选均不持有缓存图的可写引用。
func copyDenseStreet(street *denseStreet) *denseStreet {
	cloner := newFinalizationCloner()
	cloner.seedPlacedGraph(street.all)
	return copyFinalizationPointer(cloner, street, cloner.buildDenseStreet)
}
