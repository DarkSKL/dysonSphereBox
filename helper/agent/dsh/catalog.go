package dsh

// 文件职责：把账号 /models 的 OpenAI 默认响应转换为 DSH 模型条目。
// 使用：Manager.Models 解析桥接输出的模型列表；边界：模型专用扩展字段由 llm 格式注册表适配，不在此重复解析。

import (
	"encoding/json"
	"errors"

	"DysonSphereBox/helper/agent/llm"
)

// parseModelPayload 职责：解析 OpenAI 默认模型列表结构并映射为账号模型；使用：模型列表获取；边界：无有效模型时返回错误。
func parseModelPayload(raw json.RawMessage) ([]Model, error) {
	if len(raw) == 0 {
		return nil, errors.New("模型列表响应为空")
	}
	infos, err := llm.ParseModelCatalog(raw, llm.ModelCatalogOptions{Provider: "dsh-account"})
	if err != nil {
		return nil, err
	}
	result := make([]Model, 0, len(infos))
	for _, info := range infos {
		result = append(result, Model{
			ID: info.ID, Name: info.Name, Description: info.Description,
			ContextWindow: info.ContextWindow, MaxOutputTokens: info.MaxOutputTokens,
			SupportedEfforts: info.SupportedEfforts, DefaultEffort: info.DefaultEffort,
		})
	}
	return result, nil
}
