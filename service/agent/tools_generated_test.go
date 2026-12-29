package agent

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// baselineTool 描述冻结的旧版工具元数据条目。
// 使用：回归比对优先于断言数量与字段；边界：不包含 Handler 指针。
type baselineTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Group       string          `json:"group"`
	Domain      string          `json:"domain"`
	ReadOnly    bool            `json:"readOnly"`
	Destructive bool            `json:"destructive"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// loadBaseline 读取旧版工具基线快照。
// 使用：TestGeneratedToolsMatchBaseline；边界：只读 testdata。
func loadBaseline(t *testing.T) []baselineTool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "mcp_tools_baseline.json"))
	if err != nil {
		t.Fatal(err)
	}
	var items []baselineTool
	if err := json.Unmarshal(data, &items); err != nil {
		t.Fatal(err)
	}
	return items
}

// canonicalJSON 规范化 JSON 文本以便结构比较。
// 使用：比较 Schema 结构；边界：对象键由 encoding/json 排序。
func canonicalJSON(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("invalid json %s: %v", string(raw), err)
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(normalized)
}

// TestGeneratedToolsMatchBaseline 校验生成注册表与旧版基线逐字段一致。
// 使用：迁移回归与后续防漂移；边界：按工具名匹配，Schema 按结构比较，描述按原文比较。
func TestGeneratedToolsMatchBaseline(t *testing.T) {
	specs := (&AgentService{}).generatedToolSpecs()
	want := loadBaseline(t)
	if len(specs) != len(want) {
		t.Fatalf("generated %d tools, baseline has %d", len(specs), len(want))
	}
	wantByName := make(map[string]baselineTool, len(want))
	for _, item := range want {
		wantByName[item.Name] = item
	}
	for index, spec := range specs {
		base, exists := wantByName[spec.Name]
		if !exists {
			t.Fatalf("tool #%d %s is not in baseline", index, spec.Name)
		}
		if spec.Description != base.Description || spec.Group != base.Group || spec.Domain != base.Domain || spec.ReadOnly != base.ReadOnly || spec.Destructive != base.Destructive {
			t.Fatalf("tool %s mismatch:\n got=%+v\nwant=%+v", spec.Name, spec, base)
		}
		gotSchema := canonicalJSON(t, spec.InputSchema)
		wantSchema := canonicalJSON(t, base.InputSchema)
		if gotSchema != wantSchema {
			t.Fatalf("tool %s schema mismatch:\n got=%s\nwant=%s", spec.Name, gotSchema, wantSchema)
		}
		if spec.Handler == nil {
			t.Fatalf("tool %s has nil handler", spec.Name)
		}
	}
}

// TestGeneratedFileUpToDate 校验版本库中的生成文件与当前注释声明一致。
// 使用：无 CI 环境下检测忘记运行 go generate 或手工修改生成文件；边界：通过 go run 调用真实生成器。
func TestGeneratedFileUpToDate(t *testing.T) {
	goBinary, err := exec.LookPath("go")
	if err != nil {
		candidate := filepath.Join(runtime.GOROOT(), "bin", "go")
		if runtime.GOOS == "windows" {
			candidate += ".exe"
		}
		goBinary = candidate
	}
	tempDir := t.TempDir()
	outPath := filepath.Join(tempDir, "zz_mcp_tools.gen.go")
	command := exec.Command(goBinary, "run", "../../cmd/mcpgen",
		"-dir", ".",
		"-pkg", "agent",
		"-out", outPath,
		"-contract-dirs", "../../service/environment,../../service/factory,../../service/forum,../../service/market,../../service/modDependence,../../service/multiplayer,../../service/seed,../../service/system",
	)
	if output, runErr := command.CombinedOutput(); runErr != nil {
		t.Fatalf("mcpgen failed: %v\n%s", runErr, string(output))
	}
	fresh, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("zz_mcp_tools.gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fresh, committed) {
		t.Fatal("zz_mcp_tools.gen.go 与当前业务函数 @MCP 注释不一致，请运行 go generate ./service/agent")
	}
}
