package mcp

// 文件职责：解释原生种子工具请求。使用：由 Agent 的后台任务调用。边界：不依赖界面或档案。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/engine"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
)

// object 职责：表示可按请求裁剪的结果。使用：最终序列化时使用。边界：不承载未校验的输入。
type object = map[string]any

// searchRequest 职责：区间搜索。使用：接收任务处理器规范化的 JSON。边界：外部工具参数由 Agent 校验。
type searchRequest struct {
	// Kind 操作名称。
	Kind string `json:"kind"`
	// Mode 搜索方式。
	Mode string `json:"mode"`
	// StartSeed 首个种子。
	StartSeed int32 `json:"startSeed"`
	// EndSeed 末个种子。
	EndSeed int32 `json:"endSeed"`
	// StartCode 原始首个种子文本。
	StartCode string `json:"startCode"`
	// EndCode 原始末个种子文本。
	EndCode string `json:"endCode"`
	// Params 生成参数。
	Params engine.GameDesc `json:"params"`
	// Rule 展示单位引擎规则。
	Rule json.RawMessage `json:"rule"`
	// MaxHits 保留数量。
	MaxHits int `json:"maxHits"`
	// StopAfterHits 停搜数量。
	StopAfterHits int64 `json:"stopAfterHits"`
	// MaxStarsPerSeed 每个种子的摘要上限。
	MaxStarsPerSeed int `json:"maxStarsPerSeed"`
	// IncludeMatchedStars 是否附带恒星摘要。
	IncludeMatchedStars bool `json:"includeMatchedStars"`
	// BatchSize 认领批次。
	BatchSize int `json:"batchSize"`
	// Concurrency 并发数。
	Concurrency int `json:"concurrency"`
}

// selector 职责：恒星选择器。使用：接收任务处理器规范化的 JSON。边界：外部工具参数由 Agent 校验。
type selector struct {
	// StarNumbers 一基恒星编号。
	StarNumbers []int `json:"starNumbers"`
	// Rule 恒星规则。
	Rule json.RawMessage `json:"rule"`
}

// planetFilter 职责：行星过滤条件。使用：接收任务处理器规范化的 JSON。边界：外部工具参数由 Agent 校验。
type planetFilter struct {
	// All 所有行星。
	All bool `json:"all"`
	// PlanetNumbers 一基行星编号。
	PlanetNumbers []int `json:"planetNumbers"`
	// Types 行星类型。
	Types []engine.PlanetType `json:"types"`
	// ThemeIDs 主题编号。
	ThemeIDs []int `json:"themeIds"`
	// OceanTypes 海洋编号。
	OceanTypes []engine.OceanItemID `json:"oceanTypes"`
	// GasTypes 气体编号。
	GasTypes []engine.GasItemID `json:"gasTypes"`
	// VeinTypes 矿脉类型。
	VeinTypes []engine.VeinType `json:"veinTypes"`
}

// limits 职责：输出限额。使用：接收任务处理器规范化的 JSON。边界：外部工具参数由 Agent 校验。
type limits struct {
	// MaxStars 恒星上限。
	MaxStars int `json:"maxStars"`
	// MaxPlanetsPerStar 行星上限。
	MaxPlanetsPerStar int `json:"maxPlanetsPerStar"`
	// MaxVeinsPerPlanet 矿脉上限。
	MaxVeinsPerPlanet int `json:"maxVeinsPerPlanet"`
	// MaxResourceItems 汇总上限。
	MaxResourceItems int `json:"maxResourceItems"`
}

// queryRequest 职责：单星系查询。使用：接收任务处理器规范化的 JSON。边界：外部工具参数由 Agent 校验。
type queryRequest struct {
	// Kind 操作名。
	Kind string `json:"kind"`
	// Seed 种子值。
	Seed int32 `json:"seed"`
	// SeedCode 种子文本。
	SeedCode string `json:"seedCode"`
	// Params 生成参数。
	Params engine.GameDesc `json:"params"`
	// StarSelector 恒星选择器。
	StarSelector selector `json:"starSelector"`
	// Include 输出字段组。
	Include []string `json:"include"`
	// PlanetFilter 行星条件。
	PlanetFilter *planetFilter `json:"planetFilter"`
	// Limits 输出限额。
	Limits limits `json:"limits"`
}

// decode 职责：严格解析任务载荷。使用：限制外部输入大小。边界：拒绝未知字段和尾部数据。
func decode(raw json.RawMessage, dst any) error {
	if len(raw) == 0 || len(raw) > 65536 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return errors.New("种子任务参数大小或格式无效")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("种子任务含多余数据")
	}
	return nil
}

// scaleOil 职责：递归换算原油阈值。使用：仅处理已校验的 MCP 输入。边界：不重复处理已编译的规则。
func scaleOil(r *engine.Rule) {
	if r.Vein == engine.VeinOil {
		r.Condition.Value *= seed.OilRuleMultiplier
		r.Condition.Max *= seed.OilRuleMultiplier
	}
	if r.Rule != nil {
		scaleOil(r.Rule)
	}
	for i := range r.Rules {
		scaleOil(&r.Rules[i])
	}
}

// compile 职责：校验并编译规则。使用：搜索与查询复用。边界：采用默认原生储量。
func compile(raw json.RawMessage) (*engine.Plan, error) {
	var r engine.Rule
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	scaleOil(&r)
	return engine.Compile(r)
}

// notify 职责：上报已确认的状态。使用：仅异步任务回调使用。边界：不直接推送 Wails 事件。
func notify(cb func(json.RawMessage), data object) {
	if cb != nil {
		b, _ := json.Marshal(data)
		cb(b)
	}
}

// Execute 职责：执行地图种子原生工具。使用：工具层传入经默认值处理的载荷。边界：取消搜索保留确认结果，查询则直接结束。
func Execute(ctx context.Context, operation string, raw json.RawMessage, progress func(json.RawMessage)) (json.RawMessage, error) {
	if ctx == nil {
		return nil, errors.New("缺少种子任务上下文")
	}
	var result object
	var err error
	switch operation {
	case "seedSearch":
		r := searchRequest{Mode: "star", EndSeed: seed.MaxSeed, Params: engine.DefaultGameDesc(), Rule: json.RawMessage(`{"type":"Birth"}`), MaxHits: 32, StopAfterHits: 32, MaxStarsPerSeed: 1, IncludeMatchedStars: true, BatchSize: 32, Concurrency: 16}
		if err = decode(raw, &r); err == nil {
			result, err = r.execute(ctx, progress)
		}
	case "seedQuery":
		r := queryRequest{Seed: 1, Params: engine.DefaultGameDesc(), Limits: limits{2, 2, 4, 6}, Include: []string{"galaxyResources", "stars", "planets", "veins", "gases"}}
		if err = decode(raw, &r); err == nil {
			result, err = r.execute(ctx, progress)
		}
	default:
		return nil, errors.New("未知种子工具操作")
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
