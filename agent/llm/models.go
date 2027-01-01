package llm

// 文件职责：实现 OpenAI 兼容模型列表接口的请求、鉴权、响应解析与错误分类。
// 使用：service/agent 的 ListModels 方法调用，供 AI 设置和主控模型选择器获取可用模型。
// 边界：不保存配置、不持久化模型列表、不记录 API Key；仅处理单次 GET /models 请求。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"DysonSphereBox/utils"
)

// 模型列表请求限制常量组：约束响应体大小与超时时间。
const (
	// maxModelsResponseBytes 职责：限制模型列表响应体读取大小；使用：ListModels 读取响应；边界：超出按响应过大处理。
	maxModelsResponseBytes = 4 * 1024 * 1024
	// modelsTimeout 职责：限制模型列表请求总耗时；使用：ListModels 创建 HTTP 客户端；边界：超时返回可展示的中文错误。
	modelsTimeout = 15 * time.Second
	// maxModelsErrorDetailRunes 职责：限制服务端错误详情展示长度；使用：错误消息拼接；边界：避免大段响应进入 UI。
	maxModelsErrorDetailRunes = 160
)

// ListModels 请求 OpenAI 兼容模型列表接口并返回去重排序后的模型名称。
// 使用：AgentService.ListModels 在用户点击获取模型列表时调用；边界：Base URL 必须为合法 http/https 地址，API Key 可为空用于无鉴权自定义服务。
// 逻辑流：1. 归一化地址并构造 GET /models => 2. 附带 Bearer 鉴权并读取受限响应 => 3. 分类 HTTP/解析错误 => 4. 提取、去重并排序模型 ID。
func ListModels(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	normalized, err := utils.NormalizeHTTPBaseURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("Base URL 无效：%w", err)
	}
	endpoint := normalized + "/models"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("构造模型列表请求失败：%w", err)
	}
	request.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(apiKey); key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	client := &http.Client{Timeout: modelsTimeout}
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("获取模型列表已取消或超时")
		}
		return nil, fmt.Errorf("获取模型列表失败：%w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxModelsResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取模型列表响应失败：%w", err)
	}
	if len(raw) > maxModelsResponseBytes {
		return nil, errors.New("模型列表响应超过大小上限")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, modelsHTTPError(response.StatusCode, raw)
	}
	models, err := parseModels(raw)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, errors.New("模型服务返回了空模型列表，可手动填写模型名称")
	}
	return models, nil
}

// modelsHTTPError 将非 2xx 响应转换为可展示的中文错误。
// 使用：ListModels 在服务端返回错误状态码时调用；边界：只附带截断后的服务端错误说明，不透传请求头或密钥。
func modelsHTTPError(status int, raw []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return errors.New("API Key 无效或未授权访问模型列表")
	case http.StatusForbidden:
		return errors.New("当前 API Key 无权访问模型列表")
	case http.StatusNotFound:
		return errors.New("当前服务不支持模型列表接口，可手动填写模型名称")
	case http.StatusTooManyRequests:
		return errors.New("模型服务请求过于频繁，请稍后重试")
	}
	message := fmt.Sprintf("模型服务返回 HTTP %d", status)
	if detail := responseErrorDetail(raw); detail != "" {
		message += "：" + detail
	}
	return errors.New(message)
}

// responseErrorDetail 从错误响应中提取简短说明。
// 使用：modelsHTTPError 拼接错误信息；边界：兼容 OpenAI error.message 与顶层 message，最多保留 160 个字符。
func responseErrorDetail(raw []byte) string {
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return ""
	}
	detail := strings.TrimSpace(payload.Error.Message)
	if detail == "" {
		detail = strings.TrimSpace(payload.Message)
	}
	runes := []rune(detail)
	if len(runes) > maxModelsErrorDetailRunes {
		return string(runes[:maxModelsErrorDetailRunes]) + "…"
	}
	return detail
}

// parseModels 从模型列表响应中提取模型标识。
// 使用：ListModels 在 2xx 响应后调用；边界：兼容 OpenAI 的 data 数组、部分兼容服务的 models 数组以及字符串数组，忽略空值与重复项。
func parseModels(raw []byte) ([]string, error) {
	var payload struct {
		Data   json.RawMessage `json:"data"`
		Models json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, errors.New("模型列表响应不是合法 JSON")
	}
	entries := payload.Data
	if len(entries) == 0 || string(entries) == "null" {
		entries = payload.Models
	}
	if len(entries) == 0 || string(entries) == "null" {
		return nil, errors.New("模型列表响应缺少 data 字段")
	}
	models := make([]string, 0)
	var objects []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(entries, &objects); err == nil {
		for _, item := range objects {
			name := strings.TrimSpace(item.ID)
			if name == "" {
				name = strings.TrimSpace(item.Name)
			}
			if name == "" {
				name = strings.TrimSpace(item.Model)
			}
			if name != "" {
				models = append(models, name)
			}
		}
	} else {
		var names []string
		if err := json.Unmarshal(entries, &names); err != nil {
			return nil, errors.New("无法解析模型列表响应，可手动填写模型名称")
		}
		for _, name := range names {
			if trimmed := strings.TrimSpace(name); trimmed != "" {
				models = append(models, trimmed)
			}
		}
	}
	unique := make(map[string]struct{}, len(models))
	result := make([]string, 0, len(models))
	for _, name := range models {
		if _, exists := unique[name]; exists {
			continue
		}
		unique[name] = struct{}{}
		result = append(result, name)
	}
	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i]) < strings.ToLower(result[j])
	})
	return result, nil
}
