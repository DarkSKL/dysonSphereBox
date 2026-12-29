package build

// 文件职责：在已通过编码的直连蓝图上给出同原料多口的接带建议。
// 使用：与成品运输说明一并生成。边界：保留外口原分配和蓝图原串，无把握时不建议等分。

import (
	"context"
	"time"

	"DysonSphereBox/helper/blueprint/build/internal/throughput"
	"DysonSphereBox/helper/quant"
)

// InputShare 职责：记录按物料联合均分的可选接线量。使用：物流详情和原料入口对照。边界：所有原料必须同时按各自份额接入，不能任意混搭。
type InputShare struct {
	// ItemID 职责：标识要均分的外部原料。使用：和外供口的物料对应。边界：不包含成品或副产物。
	ItemID int `json:"itemId"`
	// PortCount 职责：保存该物料的外部带口数。使用：提示需要的上游分路。边界：不少于两口。
	PortCount int `json:"portCount"`
	// RatePerMinute 职责：显示单口每分钟份额。使用：兼容浮点视图。边界：计算使用精确分数。
	RatePerMinute float64 `json:"ratePerMinute"`
	// RatePerMinuteExact 职责：保留每个带口的无损速率。使用：接线和复制。边界：已经按口数均分，不能再次除以口数。
	RatePerMinuteExact quant.ExactNumber `json:"ratePerMinuteExact"`
}

// addInputShares 职责：按本次编码实物的每一条边界同时试算同料均分。使用：成品说明附带的限时建议。
// 边界：不改动生产计划和真实接口，不合并现有候选证明。约束不成立或超时都不把原图判为失败。
func (v *ResultTransportUpgrade) addInputShares(ctx context.Context, req Request, r Result) {
	s := r.LogisticsSummary
	if req.Mode != 1 || req.Setting.UseMixed || req.Setting.EnableIntermediateBuffer || s == nil || len(s.ExternalPorts) < 3 || len(r.statisticsRecords) != r.BuildingCount || r.BuildingCount == 0 {
		return
	}
	budget := 100 * time.Millisecond
	if until, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(until)-500*time.Millisecond)
	}
	if budget <= 0 || ctx.Err() != nil {
		return
	}
	var multi bool
	seen := map[int]bool{}
	for _, p := range s.ExternalPorts {
		switch p.Kind {
		case "external-input":
			if seen[p.ItemID] {
				multi = true
			}
			seen[p.ItemID] = true
		case "leftover", "target-output":
		default:
			return
		}
	}
	if !multi {
		return
	}
	local, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	lines, ports, ok := transportEndpoints(r.Bindings, s.ExternalPorts)
	if !ok {
		return
	}
	values, repeated := throughput.EqualInputs(local, r.statisticsRecords, req.Plan, lines, ports, 95)
	if !repeated {
		return
	}
	check := LogisticsCheck{RuleID: "external-input-equal-share", Status: "unverified", Message: "同料多口未能确认可同时均分。请按下方各外部入口的原计划流量分别接带。"}
	shares := make([]InputShare, 0, len(values))
	for _, g := range values {
		exact, n, err := quant.ToExactNumberChecked(g.Rate)
		if err != nil || exact == nil {
			return
		}
		shares = append(shares, InputShare{ItemID: g.Item, PortCount: g.Count, RatePerMinute: n, RatePerMinuteExact: *exact})
	}
	if len(shares) > 0 {
		check.Status = "passed"
		check.Message = "同料多口可同时均分。按每种原料的总量平均接入所有对应入口，带爪运力按 95% 计仍有可行分流。原计划接线量保留在下方。"
		v.shares = shares
	}
	v.checks = append(v.checks, check)
	v.bytes += int64(len(check.Message) + 256)
	for _, g := range v.shares {
		n := g.RatePerMinuteExact
		v.bytes += int64(256 + len(n.Numerator) + len(n.Denominator) + len(n.Decimal))
	}
}

// transportEndpoints 职责：将已验证的生产归属、目标、外供与剩余口投影到实际运输网络。使用：升档建议和接线均分共用。
// 边界：不忽略未知端口，不借用界面显示的舍入值，不更改源索引。
func transportEndpoints(bindings []ProductionBinding, external []BoundaryPort) ([]throughput.Line, []throughput.Port, bool) {
	lines := make([]throughput.Line, len(bindings))
	for i, l := range bindings {
		lines[i] = throughput.Line{Production: l.ProductionIndex, Machines: l.MachineIndices}
	}
	ports := make([]throughput.Port, len(external))
	for i, p := range external {
		if p.Kind != "external-input" && p.Kind != "target-output" && p.Kind != "leftover" || p.rate == nil {
			return nil, nil, false
		}
		ports[i] = throughput.Port{Index: p.BuildingIndex, Item: p.ItemID, Supply: p.Kind == "external-input", Rate: p.rate}
	}
	return lines, ports, true
}
