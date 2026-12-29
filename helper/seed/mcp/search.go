package mcp

// 文件职责：执行有序 MCP 区间搜索。使用：以停搜阈值和保留条数分别裁剪。边界：不持久化搜索数据。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/engine"
	"DysonSphereBox/helper/seed/scanner"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
)

// execute 职责：扫描并投影结果。使用：已确认的位图按序保留。边界：取消只返回已提交区间。
// 逻辑流：换算规则，按限额运行调度器，截取有界命中，最后仅生成需要展示的恒星。
func (r searchRequest) execute(ctx context.Context, cb func(json.RawMessage)) (object, error) {
	if r.Mode != "star" && r.Mode != "galaxy" || r.StopAfterHits < -1 || r.StopAfterHits == 0 || r.MaxHits < 1 || r.MaxHits > 1024 || r.MaxStarsPerSeed < 1 || r.MaxStarsPerSeed > 5 || r.Concurrency < 1 || r.Concurrency > 32 || !slices.Contains([]int{16, 32, 64, 128, 256}, r.BatchSize) {
		return nil, errors.New("搜索模式、并发或数量上限无效")
	}
	plan, err := compile(r.Rule)
	if err != nil {
		return nil, err
	}
	start, end := fmt.Sprintf("%08d", r.StartSeed), fmt.Sprintf("%08d", r.EndSeed)
	retained := make([]scanner.Hit, 0, r.MaxHits)
	state := func(stage string, p scanner.Progress) object {
		next := ""
		if p.NextPosition < p.Total {
			next = fmt.Sprintf("%08d", int64(r.StartSeed)+p.NextPosition)
		}
		return object{"stage": stage, "startSeed": start, "endSeed": end, "nextSeed": next, "queried": p.NextPosition, "total": p.Total, "matchedSeedCount": p.HitCount, "retainedHitCount": len(retained), "truncated": p.HitCount > int64(len(retained)) || stage != "searching" && p.NextPosition < p.Total}
	}
	p, err := scanner.Scan(ctx, scanner.Options{Source: scanner.Source{Start: r.StartSeed, End: r.EndSeed}, Params: r.Params, Plan: plan, Workers: min(r.Concurrency, runtime.GOMAXPROCS(0)), BatchSize: r.BatchSize, StopAfterHits: max(0, r.StopAfterHits),
		OnCommit: func(c scanner.Commit) error {
			retained = append(retained, c.Hits[:min(len(c.Hits), r.MaxHits-len(retained))]...)
			return nil
		},
		OnProgress: func(p scanner.Progress) {
			if p.Status == scanner.Running {
				notify(cb, state("searching", p))
			}
		},
	})
	if err != nil && p.Status != scanner.Cancelled {
		return nil, err
	}
	stage, reason, suffix := "completed", "rangeComplete", ""
	if p.Status == scanner.Cancelled {
		stage, reason, suffix = "canceled", "canceled", "，搜索已取消"
	} else if p.Status == scanner.Limited {
		reason, suffix = "hitLimit", "，已达到停搜阈值"
	}
	progress := state(stage, p)
	truncated := progress["truncated"].(bool)
	candidates := make([]object, 0, len(retained))
	for _, h := range retained {
		c := object{"seed": fmt.Sprintf("%08d", h.Seed), "seedValue": h.Seed, "matchedStarCount": len(h.Indexes)}
		if r.Mode == "galaxy" {
			c["mode"] = "galaxy"
			c["galaxyMatched"] = true
			c["matchedStarCount"] = 0
		} else if r.IncludeMatchedStars {
			indexes := h.Indexes[:min(len(h.Indexes), r.MaxStarsPerSeed)]
			selected, err := engine.MatchedStars(h.Seed, r.Params, indexes)
			if err != nil {
				return nil, err
			}
			summaries := make([]object, 0, len(selected))
			for _, s := range selected {
				v := starSummary(s)
				v["resources"] = resources(s.Resources, nil)
				summaries = append(summaries, v)
			}
			c["matchedStars"] = summaries
			c["matchedStarsTruncated"] = len(indexes) < len(h.Indexes)
			truncated = truncated || len(indexes) < len(h.Indexes)
		}
		candidates = append(candidates, c)
	}
	progress["truncated"] = truncated
	notify(cb, progress)
	summary := fmt.Sprintf("区间 %s–%s 命中 %d 个种子，返回 %d 个%s", start, end, p.HitCount, len(candidates), suffix)
	return object{"summary": summary, "mode": r.Mode, "range": object{"startSeed": start, "endSeed": end}, "params": r.Params, "resourceMode": "estimate", "engineVersion": seed.EngineVersion, "ruleVersion": seed.RuleVersion, "scannedSeeds": p.NextPosition, "stopReason": reason, "progress": progress, "matchedSeedCount": p.HitCount, "returnedSeedCount": len(candidates), "truncated": truncated, "candidates": candidates, "hits": candidates}, nil
}
