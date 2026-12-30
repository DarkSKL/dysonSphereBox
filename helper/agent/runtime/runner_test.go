package runtime

// 文件职责：验证独立模型执行器的续轮、隔离和退出约束。
// 使用：后端 Agent 运行回归测试；边界：通过内存 HTTP 响应模拟模型，不调用外部服务。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"DysonSphereBox/helper/agent/llm"
)

// TestIndependentRuns 职责：验证并行运行的上下文隔离；使用：复用工具调用 ID 模拟不同 Agent；边界：每轮由调用方独立提供历史和工具。
func TestIndependentRuns(t *testing.T) {
	for _, identity := range []string{"planner", "worker"} {
		t.Run(identity, func(t *testing.T) {
			t.Parallel()
			history := []llm.Message{{Role: "user", Content: identity}}
			call := llm.ToolCall{ID: "same-id", Type: "function", Function: llm.ToolCallFunction{Name: "inspect", Arguments: "{}"}}
			requests := 0
			cfg := llm.Config{BaseURL: "https://example.invalid", Model: "test", ThinkingProtocol: llm.ThinkingDeepSeek, Effort: "high"}
			cfg.Request = func(req *http.Request) (*http.Response, error) {
				requests++
				var input struct {
					Messages []llm.Message         `json:"messages"`
					Tools    []llm.ToolDefEnvelope `json:"tools"`
				}
				if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
					return nil, err
				}
				if input.Messages[0].Content != identity || len(input.Tools) != 1 || input.Tools[0].Function.Name != fmt.Sprintf("%s-%d", identity, requests) {
					return nil, errors.New("本轮上下文或工具范围错误")
				}
				reply := llm.Message{Role: "assistant", Content: "完成"}
				if requests == 1 {
					reply.ToolCalls = []llm.ToolCall{call}
					reply.ReasoningContent = identity + "-reasoning"
				} else if len(input.Messages) != 3 || input.Messages[1].ReasoningContent != identity+"-reasoning" || input.Messages[2].ToolCallID != call.ID {
					return nil, errors.New("工具续轮上下文未正确隔离")
				}
				return modelResponse(reply), nil
			}
			err := Run(context.Background(), cfg, 3, Callbacks{
				Prepare: func(round int) (Request, error) {
					return Request{History: history, Tools: []llm.ToolDef{{Name: fmt.Sprintf("%s-%d", identity, round), Parameters: json.RawMessage(`{}`)}}}, nil
				},
				Handle: func(round int, response Response) (bool, error) {
					if response.Err != nil {
						return false, response.Err
					}
					if round == 1 {
						history = append(history, llm.Message{Role: "assistant", ToolCalls: response.Message.ToolCalls}, llm.Message{Role: "tool", ToolCallID: call.ID, Content: "ok"})
						return true, nil
					}
					if response.Message.Content != "完成" {
						return false, errors.New("最终回复错误")
					}
					return false, nil
				},
			})
			if err != nil || requests != 2 || history[1].ReasoningContent != "" {
				t.Fatalf("run: err=%v requests=%d history=%+v", err, requests, history)
			}
		})
	}
}

// TestRunStreamsWhenRequested 职责：验证交互会话仍接收流式增量；使用：回归检查共享执行器；边界：使用内存响应模拟 SSE。
func TestRunStreamsWhenRequested(t *testing.T) {
	cfg := llm.Config{BaseURL: "https://example.invalid", Model: "test"}
	cfg.Request = func(req *http.Request) (*http.Response, error) {
		var input struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
			return nil, err
		}
		if !input.Stream {
			return nil, errors.New("请求未开启流式回复")
		}
		body := "data: {\"choices\":[{\"delta\":{\"content\":\"回复\"}}]}\n\ndata: [DONE]\n\n"
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	}
	var preview string
	err := Run(context.Background(), cfg, 1, Callbacks{
		Prepare: func(int) (Request, error) {
			return Request{Stream: func(message llm.Message) { preview = message.Content }}, nil
		},
		Handle: func(_ int, response Response) (bool, error) {
			if response.Err != nil {
				return false, response.Err
			}
			if preview != "回复" || response.Message.Content != preview {
				t.Fatalf("流式预览 = %q，最终回复 = %q", preview, response.Message.Content)
			}
			return false, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestRunStops 职责：验证执行器在取消、模型错误或轮数耗尽时退出；使用：避免后台任务无界续轮；边界：不运行实际工具。
func TestRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	requests := 0
	cfg := llm.Config{BaseURL: "https://example.invalid", Model: "test", Request: func(req *http.Request) (*http.Response, error) {
		requests++
		return modelResponse(llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "call", Type: "function", Function: llm.ToolCallFunction{Name: "inspect", Arguments: "{}"}}}}), nil
	}}
	callbacks := Callbacks{
		Prepare: func(round int) (Request, error) { return Request{}, nil },
		Handle:  func(round int, response Response) (bool, error) { return true, nil },
	}
	if err := Run(ctx, cfg, 2, callbacks); err == nil || !strings.Contains(err.Error(), "2 轮") || requests != 2 {
		t.Fatalf("round limit: err=%v requests=%d", err, requests)
	}
	callbacks.Handle = func(round int, response Response) (bool, error) { cancel(); return true, nil }
	if err := Run(ctx, cfg, 1, callbacks); !errors.Is(err, context.Canceled) || requests != 3 {
		t.Fatalf("cancel: err=%v requests=%d", err, requests)
	}
	cfg.Request = func(req *http.Request) (*http.Response, error) { return nil, errors.New("network failed") }
	seen := false
	callbacks.Handle = func(round int, response Response) (bool, error) { seen = response.Err != nil; return true, nil }
	if err := Run(context.Background(), cfg, 3, callbacks); err == nil || !seen {
		t.Fatalf("model error: err=%v seen=%t", err, seen)
	}
}

// modelResponse 职责：构造兼容模型响应；使用：模拟账号传输；边界：仅用于测试。
func modelResponse(reply llm.Message) *http.Response {
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": reply}}})
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}
}
