package llm

// 文件职责：验证 OpenAI 兼容模型列表请求的鉴权、解析排序与错误分类。
// 使用：执行 go test ./helper/agent/llm 时由测试框架调用。
// 边界：仅使用本地 httptest 服务，不访问真实厂商接口。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestListModelsParsesAndSorts 验证模型列表请求附带 Bearer 鉴权并完成去重排序。
// 使用：覆盖标准 data 数组响应；边界：重复与乱序条目应按模型名去重后排序。
func TestListModelsParsesAndSorts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/v1/models" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("unexpected authorization header: %q", got)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"data":[{"id":"z-model"},{"id":"a-model"},{"id":"a-model"}]}`))
	}))
	defer server.Close()
	models, err := ListModels(context.Background(), server.URL+"/v1", "test-key")
	if err != nil {
		t.Fatalf("ListModels returned error: %v", err)
	}
	if len(models) != 2 || models[0] != "a-model" || models[1] != "z-model" {
		t.Fatalf("unexpected models: %#v", models)
	}
}

// TestListModelsSupportsStringModels 验证兼容 models 字符串数组响应。
// 使用：覆盖部分自定义 OpenAI 兼容服务的非标准列表结构；边界：空字符串应被忽略。
func TestListModelsSupportsStringModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"models":["model-b","","model-a"]}`))
	}))
	defer server.Close()
	models, err := ListModels(context.Background(), server.URL, "")
	if err != nil {
		t.Fatalf("ListModels returned error: %v", err)
	}
	if len(models) != 2 || models[0] != "model-a" || models[1] != "model-b" {
		t.Fatalf("unexpected models: %#v", models)
	}
}

// TestListModelsClassifiesNotFound 验证不支持模型列表的 404 响应给出可操作提示。
// 使用：设置页展示手动填写模型兜底提示；边界：错误信息应包含手动填写建议。
func TestListModelsClassifiesNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte(`{"error":{"message":"not found"}}`))
	}))
	defer server.Close()
	_, err := ListModels(context.Background(), server.URL, "")
	if err == nil || !strings.Contains(err.Error(), "手动填写") {
		t.Fatalf("expected manual fallback hint, got %v", err)
	}
}

// TestListModelsRejectsEmptyList 验证空模型列表返回错误以触发前端手动兜底。
// 使用：覆盖服务返回空 data 数组的场景；边界：不应返回空成功结果。
func TestListModelsRejectsEmptyList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()
	if _, err := ListModels(context.Background(), server.URL, ""); err == nil {
		t.Fatal("expected error for empty model list")
	}
}
