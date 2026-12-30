package seed

// 文件职责：处理单星系查询。使用：按恒星选择、行星过滤和输出限制构造请求。边界：不把原始星图传入会话。

import (
	"DysonSphereBox/agent/tasks"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/toolkit"
)

// defaultSeedQuerySeed 职责：提供单星系默认种子。使用：省略时应用。边界：区间搜索使用独立默认值。
const defaultSeedQuerySeed = "00000001"

// startSeedGalaxyQueryTaskArgs 职责：描述星系查询；使用：模型输入；边界：只读取显式选择的明细。
type startSeedGalaxyQueryTaskArgs struct {
	payload      seedQueryTaskPayload // 校验后生成。
	Seed         string               `json:"seed"`         // Seed 单星系查询使用的十进制种子。
	Params       Parameters           `json:"params"`       // Params 星数、资源和黑雾参数。
	StarSelector StarSelector         `json:"starSelector"` // StarSelector 按编号或规则过滤目标恒星。
	Include      []string             `json:"include"`      // Include 请求展开的明细种类，受输出预算限制。
	PlanetFilter *PlanetFilter        `json:"planetFilter"` // PlanetFilter 在展开行星内容时生效。
	Limits       Limits               `json:"limits"`       // Limits 各类明细的独立数量预算。
}

// seedQueryTaskPayload 职责：传递单星系查询；使用：种子引擎；边界：明细受限额约束。
type seedQueryTaskPayload struct {
	Kind         string        `json:"kind"`         // Kind 由适配器固定的任务类型。
	Seed         int           `json:"seed"`         // Seed 单星系查询使用的十进制种子。
	SeedCode     string        `json:"seedCode"`     // SeedCode 规范为八位的星系种子。
	Params       Parameters    `json:"params"`       // Params 星数、资源和黑雾参数。
	StarSelector StarSelector  `json:"starSelector"` // StarSelector 按编号或规则过滤目标恒星。
	Include      []string      `json:"include"`      // Include 请求展开的明细种类，受输出预算限制。
	PlanetFilter *PlanetFilter `json:"planetFilter"` // PlanetFilter 在展开行星内容时生效。
	Limits       Limits        `json:"limits"`       // Limits 各类明细的独立数量预算。
}

// normalize 职责：规范恒星与行星选择。使用：组装引擎约定的有效载荷。边界：保留显式空列表与省略字段的语义。
func (input *startSeedGalaxyQueryTaskArgs) normalize() error {
	if strings.TrimSpace(input.Seed) == "" {
		input.Seed = defaultSeedQuerySeed
	}
	selectorRuleEmpty := len(bytes.TrimSpace(input.StarSelector.Rule)) == 0 || bytes.Equal(bytes.TrimSpace(input.StarSelector.Rule), []byte("null"))
	if len(input.StarSelector.StarNumbers) == 0 && selectorRuleEmpty {
		input.StarSelector.StarNumbers = []int{1}
	}
	if len(input.Include) == 0 {
		input.Include = []string{"galaxyResources", "stars", "planets", "veins", "gases"}
	}
	if input.PlanetFilter == nil && needsPlanets(input.Include) {
		input.PlanetFilter = &PlanetFilter{All: true}
	}
	seed, seedCode, err := ParseCode(input.Seed, "seed")
	if err != nil {
		return err
	}
	params, err := NormalizeParams(input.Params)
	if err != nil {
		return err
	}
	starNumbers, err := NormalizeStars(input.StarSelector, params.StarCount)
	if err != nil {
		return err
	}
	if starNumbers == nil {
		starNumbers = []int{}
	}
	include, err := NormalizeInclude(input.Include)
	if err != nil {
		return err
	}
	planetFilter, err := NormalizePlanets(input.PlanetFilter, include)
	if err != nil {
		return err
	}
	limits, err := NormalizeLimits(input.Limits)
	if err != nil {
		return err
	}

	input.payload = seedQueryTaskPayload{
		Kind:     agentConstant.SeedTaskKindQuery,
		Seed:     seed,
		SeedCode: seedCode,
		Params:   params,
		StarSelector: StarSelector{
			StarNumbers: starNumbers,
			Rule:        input.StarSelector.Rule,
		},
		Include:      include,
		PlanetFilter: planetFilter,
		Limits:       limits,
	}
	return nil
}

// ToolStartSeedGalaxyQueryTask 职责：启动单星系查询。使用：立即返回原始句柄。边界：序列化失败不建立任务。
func (s Tools) ToolStartSeedGalaxyQueryTask() toolkit.Handler {
	return toolkit.Adapt(s.ready(), (*startSeedGalaxyQueryTaskArgs).normalize, func(ctx context.Context, in startSeedGalaxyQueryTaskArgs) (tasks.TaskResult, error) {
		encoded, err := json.Marshal(in.payload)
		if err != nil {
			return tasks.TaskResult{}, errors.New("星系查询参数序列化失败")
		}
		return s.Host.Start(ctx, in.payload.Kind, "已创建星系查询任务", Progress{Stage: "queued"}, encoded), nil
	}, nil)
}
