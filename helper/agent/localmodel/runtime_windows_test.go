package localmodel

// 文件职责：以测试二进制模拟引擎，验证真实 Windows 作业、无窗口、模型和资源生命周期。使用：go test。边界：不下载权重或依赖显卡。

import (
	"archive/zip"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"DysonSphereBox/helper/agent/llm"
	"golang.org/x/sys/windows"
)

// TestMain 在引擎子进程模式检查参数并提供回环响应，普通测试照常运行。
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != "llama-server.exe" {
		os.Exit(m.Run())
	}
	args := map[string]string{}
	for i, arg := range os.Args[:len(os.Args)-1] {
		args[arg] = os.Args[i+1]
	}
	hwnd, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	if hwnd != 0 || args["--ctx-size"] != "32768" || args["--parallel"] != "1" || args["--host"] != "127.0.0.1" || args["-ngl"] != "0" || args["--no-webui"] == "" || args["--api-key"] == "" {
		os.Exit(2)
	}
	http.ListenAndServe("127.0.0.1:"+args["--port"], http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+args["--api-key"] {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprintf(w, `{"data":[{"id":%q}]}`, args["--alias"])
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"完成"}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	os.Exit(3)
}

// TestEngineLifecycle 验证自动回退、复用、直连与关闭，模拟引擎不执行推理。
func TestEngineLifecycle(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "engine", "cpu")
	model := "测试 模型.gguf"
	for _, p := range []string{dir, filepath.Join(root, "models")} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Link(exe, filepath.Join(dir, "llama-server.exe")); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "models", model), []byte("GGUF01234567890123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var manager Manager
	defer manager.Stop(true)
	cfg, err := manager.Acquire(ctx, root, model, "auto")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := llm.NewClient(cfg).Complete(ctx, []llm.Message{{Role: "user", Content: "测试"}}, nil)
	if err != nil || reply.Content != "完成" {
		t.Fatalf("直连失败 %v", err)
	}
	if manager.Stop(false) == nil {
		t.Fatal("不应中断正在使用的模型")
	}
	manager.Release()
	second, err := manager.Acquire(ctx, root, model, "auto")
	if err != nil || second.APIKey != cfg.APIKey {
		t.Fatal("未复用引擎", err)
	}
	manager.Release()
	var dup windows.Handle
	self := windows.CurrentProcess()
	if err = windows.DuplicateHandle(self, manager.proc.handle, self, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(dup)
	if err = manager.Stop(true); err != nil {
		t.Fatal(err)
	}
	if result, _ := windows.WaitForSingleObject(dup, 1000); result != windows.WAIT_OBJECT_0 {
		t.Fatal("引擎未随作业关闭")
	}
	if _, err = manager.Acquire(ctx, root, model, "cpu"); err == nil {
		t.Fatal("退出后不得重启")
	}
}

// TestResourceInstall 验证校验失败、目录穿越、独立后端安装与失败保护，不修改实际资源库。
func TestResourceInstall(t *testing.T) {
	root := t.TempDir()
	var m Manager
	for _, name := range []string{"../a.gguf", "D:evil.gguf", "a/b.gguf", "a.gguf:evil.gguf", "file.zip"} {
		if validName(name) {
			t.Fatal(name)
		}
	}
	file := filepath.Join(root, "test.gguf")
	if err := os.WriteFile(file, []byte("GGUF01234567890123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	if m.Install(root, "model", file, "", "wrong", "") == nil || len(Models(root)) != 0 {
		t.Fatal("错误摘要不应安装")
	}
	if err := m.Install(root, "model", file, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if len(Models(root)) != 1 || m.Install(root, "model", file, "", "", "") == nil {
		t.Fatal("重复导入覆盖了模型")
	}
	archive := filepath.Join(root, "engine.zip")
	for _, files := range [][]string{{"llama-server.exe"}, {"llama-server.exe", "ggml-vulkan.dll"}, {"cpu/llama-server.exe", "cuda/llama-server.exe", "vulkan/llama-server.exe"}} {
		f, err := os.Create(archive)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for _, name := range files {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprint(w, "测试")
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		f.Close()
		err = m.Install(root, "engine", archive, "", "", "")
		if (err == nil) != (len(files) != 3) || !Installed(root, "cpu") {
			t.Fatal("引擎安装结果异常", err)
		}
	}
	if !Installed(root, "vulkan") || Installed(root, "cuda") {
		t.Fatal("独立后端安装状态错误")
	}
}
