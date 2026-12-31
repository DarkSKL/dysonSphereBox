package seed

// 文件职责：处理区间搜索的强类型输入。使用：统一默认范围、规则、批次和并发。边界：只有通过校验的请求才会交给任务宿主。

import (
	"DysonSphereBox/agent/tasks"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/toolkit"
)

// 职责：统一种子扫描的默认参数和上限；使用：构造后台请求；边界：不能越过引擎限制。
const (
	defaultSeedMaxHits = 32
	maxSeedMaxHits     = 1024
	// defaultSeedStopAfterHits 是区间搜索默认停搜阈值，省略参数时使用。
	defaultSeedStopAfterHits = 32
	maxSeedStarsPerSeed      = 5
	maxSeedRangeLength       = 100_000_000
	defaultSeedSearchStart   = "0"
	defaultSeedSearchEnd     = "99999999"
	defaultSeedSearchMode    = "star"
	defaultSeedConcurrency   = 16
	maxSeedConcurrency       = 32
)

// startSeedSearchTaskArgs 职责：描述区间查询；使用：模型输入；边界：规则和命中数仍需校验。
type startSeedSearchTaskArgs struct {
	payload   seedSearchTaskPayload // 校验后构造，无法由模型直接注入。
	Mode      string                `json:"mode"`      // Mode 区间扫描使用的恒星或星系模式。
	StartSeed string                `json:"startSeed"` // StartSeed 包含在区间内的起始种子。
	EndSeed   string                `json:"endSeed"`   // EndSeed 包含在区间内的最终种子。
	Params    Parameters            `json:"params"`    // Params 星数、资源和黑雾参数。
	Rule      json.RawMessage       `json:"rule"`      // Rule 由工具校验的原始筛选表达式。
	MaxHits   int                   `json:"maxHits"`   // MaxHits 返回的命中上限，独立于停搜阈值。
	// StopAfterHits 控制提前停搜；省略使用默认值，-1 扫完整个区间。
	StopAfterHits       *int  `json:"stopAfterHits"`
	MaxStarsPerSeed     int   `json:"maxStarsPerSeed"`     // MaxStarsPerSeed 每个命中种子的恒星上限。
	IncludeMatchedStars *bool `json:"includeMatchedStars"` // IncludeMatchedStars 是否返回命中恒星摘要。
	BatchSize           int   `json:"batchSize"`           // BatchSize 单批种子数，仅允许预设档位。
	Concurrency         int   `json:"concurrency"`         // Concurrency 任务工作协程数量上限。
}

// seedSearchTaskPayload 职责：传递已校验的区间搜索；使用：种子引擎；边界：不包含权限或会话信息。
type seedSearchTaskPayload struct {
	Kind      string          `json:"kind"`      // Kind 由适配器固定的任务类型。
	Mode      string          `json:"mode"`      // Mode 区间扫描使用的恒星或星系模式。
	StartSeed int             `json:"startSeed"` // StartSeed 包含在区间内的起始种子。
	EndSeed   int             `json:"endSeed"`   // EndSeed 包含在区间内的最终种子。
	StartCode string          `json:"startCode"` // StartCode 补零的区间起点，用于进度显示。
	EndCode   string          `json:"endCode"`   // EndCode 已补零的区间终点，用于进度显示。
	Params    Parameters      `json:"params"`    // Params 星数、资源和黑雾参数。
	Rule      json.RawMessage `json:"rule"`      // Rule 由工具校验的原始筛选表达式。
	MaxHits   int             `json:"maxHits"`   // MaxHits 返回的命中上限，独立于停搜阈值。
	// StopAfterHits 向原生扫描器传递已校验的停搜阈值，与返回条数独立。
	StopAfterHits       int  `json:"stopAfterHits"`
	MaxStarsPerSeed     int  `json:"maxStarsPerSeed"`     // MaxStarsPerSeed 每个命中种子的恒星上限。
	IncludeMatchedStars bool `json:"includeMatchedStars"` // IncludeMatchedStars 是否返回命中恒星摘要。
	BatchSize           int  `json:"batchSize"`           // BatchSize 单批种子数，仅允许预设档位。
	Concurrency         int  `json:"concurrency"`         // Concurrency 任务工作协程数量上限。
}

// normalize 职责：验证完整搜索请求并生成原生输入。使用：服务检查前调用。边界：显式停搜值与未提供字段分开处理。
func (input *startSeedSearchTaskArgs) normalize() error {
	mode, err := toolkit.OneOf(input.Mode, defaultSeedSearchMode, "mode", "star", "galaxy")
	if err != nil {
		return errors.New("mode 只能为 star 或 galaxy")
	}
	if strings.TrimSpace(input.StartSeed) == "" {
		input.StartSeed = defaultSeedSearchStart
	}
	if strings.TrimSpace(input.EndSeed) == "" {
		input.EndSeed = defaultSeedSearchEnd
	}
	start, startCode, err := ParseCode(input.StartSeed, "startSeed")
	if err != nil {
		return err
	}
	end, endCode, err := ParseCode(input.EndSeed, "endSeed")
	if err != nil {
		return err
	}
	if start > end {
		return errors.New("startSeed 不能大于 endSeed")
	}
	if end-start+1 > maxSeedRangeLength {
		return fmt.Errorf("种子区间长度不能超过 %d", maxSeedRangeLength)
	}
	params, err := NormalizeParams(input.Params)
	if err != nil {
		return err
	}
	rawRule := bytes.TrimSpace(input.Rule)
	if len(rawRule) == 0 || bytes.Equal(rawRule, []byte("null")) {
		rawRule = json.RawMessage(`{"type":"Birth"}`)
	}
	rule, err := ValidateRule(rawRule, "rule")
	if err != nil {
		return err
	}
	maxHits, err := toolkit.BoundedLimit(input.MaxHits, defaultSeedMaxHits, maxSeedMaxHits, "maxHits")
	if err != nil {
		return err
	}
	stopAfterHits := defaultSeedStopAfterHits
	if input.StopAfterHits != nil {
		stopAfterHits = *input.StopAfterHits
	}
	if stopAfterHits != -1 && stopAfterHits < 1 {
		return errors.New("stopAfterHits 必须为正整数或 -1（搜索完整区间）")
	}
	maxStarsPerSeed, err := toolkit.BoundedLimit(input.MaxStarsPerSeed, 1, maxSeedStarsPerSeed, "maxStarsPerSeed")
	if err != nil {
		return err
	}
	includeMatchedStars := true
	if input.IncludeMatchedStars != nil {
		includeMatchedStars = *input.IncludeMatchedStars
	}
	batchSize := input.BatchSize
	if batchSize == 0 {
		batchSize = 32
	}
	switch batchSize {
	case 16, 32, 64, 128, 256:
	default:
		return errors.New("batchSize 只能为 16、32、64、128 或 256")
	}
	concurrency, err := toolkit.BoundedLimit(input.Concurrency, defaultSeedConcurrency, maxSeedConcurrency, "concurrency")
	if err != nil {
		return err
	}

	input.payload = seedSearchTaskPayload{
		Kind:                agentConstant.SeedTaskKindSearch,
		Mode:                mode,
		StartSeed:           start,
		EndSeed:             end,
		StartCode:           startCode,
		EndCode:             endCode,
		Params:              params,
		Rule:                rule,
		MaxHits:             maxHits,
		StopAfterHits:       stopAfterHits,
		MaxStarsPerSeed:     maxStarsPerSeed,
		IncludeMatchedStars: includeMatchedStars,
		BatchSize:           batchSize,
		Concurrency:         concurrency,
	}
	return nil
}

// ToolStartSeedSearchTask 职责：提交区间计算。使用：立即返回原始任务句柄。边界：不阻塞对话等待计算完成。
func (s Tools) ToolStartSeedSearchTask() toolkit.Handler {
	return toolkit.Adapt(s.ready(), (*startSeedSearchTaskArgs).normalize, func(ctx context.Context, in startSeedSearchTaskArgs) (tasks.TaskResult, error) {
		p := in.payload
		encoded, err := json.Marshal(p)
		if err != nil {
			return tasks.TaskResult{}, errors.New("种子搜索参数序列化失败")
		}
		progress := Progress{Stage: "queued", StartSeed: p.StartCode, EndSeed: p.EndCode, NextSeed: p.StartCode, Total: p.EndSeed - p.StartSeed + 1}
		return s.Host.Start(ctx, p.Kind, "已创建种子搜索任务", progress, encoded), nil
	}, nil)
}
