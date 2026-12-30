package build

// 文件职责：在同一许可纬带内复制已接通的厂区，用物理带图重新建立整厂证据。
// 使用：在厂内路由完成后统一布置供电。边界：不共享分拣器、生产行、端点或运力，最终仍校验整厂。

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/utils/exact"
)

// assembleIndependentFactory 职责：生成主区与必要的尾区，合并后统一补电和交付。使用：仅经独立首试进入。边界：局部暂存结果不发布为完整预览，不触发嵌套搜索。
// 逻辑流：1. 重算可行份额 => 2. 每种份额分别接通机器与真实端口 => 3. 合并证据并一次性完成全局服务。
func assembleIndependentFactory(ctx context.Context, input *PreparedInput, spec ConnectedCandidateSpec, preview *generationPreview) (*builder, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	plan := input.directCellPlan()
	if spec.IndependentCells < 2 || plan.length() != spec.IndependentCells {
		return nil, independentCellError("分区份额与候选不一致")
	}
	base, err := assembleConnectedUnit(ctx, input, spec, nil, plan.main)
	if err != nil {
		return base, err
	}
	defer func() { base.setting.DisableVerticalBelts = input.request.Setting.DisableVerticalBelts }()
	var tail *builder
	if exact.IsPositive(plan.tail) {
		tail, err = assembleConnectedUnit(ctx, input, spec, nil, plan.tail)
		if err != nil {
			return base, err
		}
	}
	base.preview = preview
	base.beginPreview()
	if err := base.expandIndependentCells(ctx, input.request, plan, tail); err != nil {
		base.rollbackPreview()
		return base, err
	}
	if err := base.fitConnectedServices(base.generationCtx, input.request); err != nil {
		return base, err
	}
	return base, ctx.Err()
}

// completeIndependentCell 职责：在展开前核对边界和物料提交状态。使用：逐个模板检查。边界：不合并未完成的线路、跨带框架或未绑定的分流节点。
func (b *builder) completeIndependentCell() bool {
	return b != nil && b.independentCells >= 2 && len(b.all) > 0 && b.mode1Deliveries != nil && b.mode1Deliveries.committed &&
		b.polarFrame == nil && b.denseBoundary != nil && b.denseProducerSplits == nil && b.cascadeTransport == nil &&
		(b.denseMaterialNetworks == nil || b.denseMaterialNetworks.committed)
}

// expandIndependentCells 职责：以西侧接口为共同基准，从南向北紧排主区和独立的收尾区。
// 使用：各分区原型完成全套真实物流后、统一供电之前。边界：没有可行纬度、总量越界或实体限额不足均交还普通候选。
// 逻辑流：1. 从实体求含尾区的总包络 => 2. 深复制同型分区和连线证据 => 3. 对齐接口与纬圈，重新核对所有边界带。
func (b *builder) expandIndependentCells(ctx context.Context, req Request, plan directCellPlan, tail *builder) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !b.completeIndependentCell() || plan.length() != b.independentCells || !plan.conserves(req.productions) ||
		!exact.Equal(b.independentShare, plan.main) ||
		exact.IsPositive(plan.tail) != (tail != nil) || tail != nil && (!tail.completeIndependentCell() ||
		tail.independentCells != plan.length() || !exact.Equal(tail.independentShare, plan.tail)) {
		return independentCellError("局部物料网络未完整提交")
	}
	size, extra := len(b.all), 0
	if tail != nil {
		extra = len(tail.all)
	}
	if size > (blueprint.MaxBuildingCount-extra)/plan.copies {
		return independentCellError("合并后实体超过蓝图上限")
	}
	lo, hi := bounds(b.all)
	stride := math.Ceil(hi.y-lo.y) + 1
	height := stride*float64(plan.copies-1) + hi.y - lo.y
	width := hi.x - lo.x
	dx, dy := 0., 0.
	if tail != nil {
		a, c := bounds(tail.all)
		dx = b.denseBoundary.minimumX - tail.denseBoundary.minimumX
		dy = lo.y + float64(plan.copies)*stride - a.y
		height = dy + c.y - lo.y
		width = max(hi.x, c.x+dx) - min(lo.x, a.x+dx)
	}
	anchors := surfaceLayoutAnchorCandidates(req.SurfaceLayout, int(math.Ceil(width))+1, int(math.Ceil(height))+1)
	if len(anchors) == 0 {
		return independentCellError("重复厂区超出所选纬带")
	}
	// 始终由未变动的源单元创建独立克隆，禁止后一个副本再次复制前面的副本。
	cells := make([]*finalizationEvidence, plan.copies-1)
	for i := range cells {
		if err := ctx.Err(); err != nil {
			return err
		}
		cells[i] = captureFinalizationEvidence(b, newFinalizationCloner())
	}
	for i, c := range cells {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.mergeIndependentCell(c, 0, float64(i+1)*stride)
	}
	if tail != nil {
		b.mergeIndependentCell(captureFinalizationEvidence(tail, newFinalizationCloner()), dx, dy)
	}
	// 每个厂区按其极侧边缘的真实格距统一拉开机器列，西侧接口不动。
	fixed := max(lo.x+2, b.denseBoundary.maximumX)
	for i := 0; i < plan.length(); i++ {
		begin, end := i*size, (i+1)*size
		if i == plan.copies {
			end = len(b.all)
		}
		// 以实际机器中心而非伸出厂区的末端传送带确定格距，避免边缘分拣器被过度拉开。
		if err := alignEquatorialRows(b.all[begin:end], fixed, lo.y-float64(anchors[0])); err != nil {
			return err
		}
	}
	if err := b.validateDenseBoundaryRoutes(ctx); err != nil {
		return err
	}
	for i := b.independentCheckStart; i < len(b.logistics.Checks); i++ {
		b.logistics.Checks[i].Message = "主分区试装，" + b.logistics.Checks[i].Message
	}
	b.logistics.Checks = append(b.logistics.Checks, LogisticsCheck{RuleID: "independent-direct-cells", Status: "passed",
		Message: fmt.Sprintf("整厂分成%d个独立厂区，共%d台生产设备。各区优先使用缓坡。已逐边核对份额和机器总数，共%d条物料连接，整厂统一复核实际带、供电和负荷。", plan.length(), req.Plan.MachineCount, len(b.transportRoutes))})
	return nil
}

// stretchIndependentCell 职责：以西侧交付边界为固定轴，修正整排的实际物理间距。
// 使用：同时投影两端和相对采样点。边界：不改单一带段高度或方向，跨界分拣器按两点之差计算。
func stretchIndependentCell(entities []*placed, fixed, scale float64) {
	stretch := func(x float64) float64 {
		if x <= fixed {
			return x
		}
		return fixed + (x-fixed)*scale
	}
	for _, p := range entities {
		p.densityCargo.relative.x = stretch(p.a.x+p.densityCargo.relative.x) - stretch(p.a.x)
		p.a.x = stretch(p.a.x)
		p.b.x = stretch(p.b.x)
	}
}

// mergeIndependentCell 职责：按物理端点而非物品编号拼接图，保留多区相同规范边的独立贡献。
// 使用：各分区在独立克隆域完成后执行。边界：只接受相同拓扑，既有交付核验状态作废，随后重跑全图。
func (b *builder) mergeIndependentCell(c *finalizationEvidence, dx, dy float64) {
	shift(c.all, dx, dy, 0)
	b.all = append(b.all, c.all...)
	b.machineLines = append(b.machineLines, c.machineLines...)
	b.transportRoutes = append(b.transportRoutes, c.transportRoutes...)
	b.denseConnectedStreets = append(b.denseConnectedStreets, c.denseConnectedStreets...)
	m, d := b.mode1Deliveries, c.mode1Deliveries
	m.verified = false
	m.groups = append(m.groups, d.groups...)
	m.inputs = append(m.inputs, d.inputs...)
	maps.Copy(m.byRoute, d.byRoute)
	maps.Copy(m.identities, d.identities)
	// 边集合只在整厂终检时重建，不能把局部放行过的边当成全厂证明。
	m.edges = nil
	// 各区可独立决定是否共轨。没有共轨的厂区，其物理连接与规范路线逐条相同。
	s, t := b.denseMaterialNetworks, c.denseMaterialNetworks
	switch {
	case s == nil && t != nil:
		previous := b.transportRoutes[:len(b.transportRoutes)-len(c.transportRoutes)]
		t.canonical = append(slices.Clone(previous), t.canonical...)
		t.physical = append(slices.Clone(previous), t.physical...)
		b.denseMaterialNetworks = t
	case s != nil && t == nil:
		s.canonical = append(s.canonical, c.transportRoutes...)
		s.physical = append(s.physical, c.transportRoutes...)
	case s != nil && t != nil:
		for _, g := range t.groups {
			g.id += len(s.groups)
		}
		s.canonical = append(s.canonical, t.canonical...)
		s.physical = append(s.physical, t.physical...)
		s.joins = append(s.joins, t.joins...)
		s.groups = append(s.groups, t.groups...)
		maps.Copy(s.bindings, t.bindings)
		maps.Copy(s.members, t.members)
		maps.Copy(s.originalOutputs, t.originalOutputs)
		maps.Copy(s.physicalOutputs, t.physicalOutputs)
	}
	boundary := b.denseBoundary
	boundary.maximumY = c.denseBoundary.maximumY + dy
	boundary.maximumX = max(boundary.maximumX, c.denseBoundary.maximumX+dx)
	boundary.levelLimitX = max(boundary.levelLimitX, c.denseBoundary.levelLimitX+dx)
	for k, v := range c.denseBoundary.outputs {
		v.x += dx
		v.y += dy
		boundary.outputs[k] = v
	}
}
