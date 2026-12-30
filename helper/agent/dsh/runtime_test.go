package dsh

// 文件职责：验证授权跳转和运行时生命周期。使用：默认离线测试，显式开启后在临时目录安装官方组件。
// 边界：不读取用户凭证，不请求登录或调用付费模型。

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestAuthorizationURL 职责：检查授权页限制；使用：覆盖伪造来源；边界：不访问网络。
func TestAuthorizationURL(t *testing.T) {
	for link, want := range map[string]bool{
		"https://platform.deepseek.com/dsh/authorize?state=a":      true,
		"http://platform.deepseek.com/dsh/authorize":               false,
		"https://platform.deepseek.com.evil.invalid/dsh/authorize": false,
		"https://user@platform.deepseek.com/dsh/authorize":         false,
		"https://platform.deepseek.com/other":                      false,
	} {
		if validURL(link) != want {
			t.Errorf("跳转校验不符合预期 %s", link)
		}
	}
}

// TestRuntime 职责：验证锁定依赖和回调组件；使用：显式开启集成测试；边界：只检查空账号。
func TestRuntime(t *testing.T) {
	if os.Getenv("DSBOX_TEST_DSH") != "1" {
		t.Skip("需要 npm 联网安装")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	if err := prepare(ctx, dir, true); err != nil {
		t.Fatal(err)
	}
	result, err := execute(ctx, dir, "check", func(string) { t.Error("不应发起登录") })
	if err != nil || result.Status != "signed-out" {
		t.Fatalf("空账号检查异常 %v %v", result, err)
	}
	// 将模拟平台仅注入本测试的独立子进程，验证真实回调及跨进程凭证持久化。
	mock, err := os.ReadFile("testdata/platform.mjs")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "platform.mjs"), mock, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODE_OPTIONS", "--import=./platform.mjs")
	opened := 0
	for i, action := range []string{"login", "status", "logout", "status"} {
		result, err = execute(ctx, dir, action, func(string) { opened++ })
		if err != nil {
			t.Fatal(action, err)
		}
		if i == 0 {
			rawModels, err := executeRaw(ctx, dir, []string{"models"}, nil, false)
			models, parseErr := parseModelPayload(rawModels.Models)
			if err != nil || parseErr != nil || rawModels.Status != "connected" || len(models) != 1 || models[0].ID != "deepseek-flash" {
				t.Fatalf("模型列表异常 %+v %v %v", models, err, parseErr)
			}
			if model := models[0]; model.DefaultEffort != "high" || !slices.Equal(model.SupportedEfforts, []string{"low", "high", "max"}) {
				t.Fatalf("模型思考档位异常 %+v", model)
			}
			auth, err := executeRaw(ctx, dir, []string{"auth", "https://api.deepseek.com/anthropic/v1/messages"}, nil, false)
			if err != nil || auth.Status != "connected" || auth.Headers["x-dsh-auth-token"] == "" {
				t.Fatalf("授权头解析异常 %v", err)
			}
		}
		if i >= 2 {
			if result.Status != "signed-out" {
				t.Fatalf("解绑失败 %v", result)
			}
		} else if result.Status != "connected" || result.Name != "Test Account" || result.Balance != "CNY 1.23" || result.Bonus != "CNY 0.50" {
			t.Fatalf("绑定异常 %v", result)
		}
	}
	if opened != 1 {
		t.Fatal("授权页打开次数异常")
	}
}
