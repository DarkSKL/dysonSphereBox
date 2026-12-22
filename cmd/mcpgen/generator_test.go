package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const stubSource = `package agent

import "encoding/json"

type AgentService struct{}

var schemaEmpty = json.RawMessage("{\"type\":\"object\"}")
`

const validToolsSource = `package agent

import (
	"context"
	"encoding/json"
)

// @mcp:tool
// @mcp:name alpha
// @mcp:description 第一个工具
// @mcp:domain read
// @mcp:access read
// @mcp:schema schemaEmpty
func (s *AgentService) toolAlpha(ctx context.Context, args json.RawMessage) (any, error) {
	return nil, nil
}

// @mcp:tool
// @mcp:name beta
// @mcp:description 第二个工具
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive true
// @mcp:schema schemaEmpty
func (s *AgentService) toolBeta(ctx context.Context, args json.RawMessage) (any, error) {
	return nil, nil
}
`

func writeSourceFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRunGeneratesToolsInOrder(t *testing.T) {
	dir := writeSourceFiles(t, map[string]string{
		"stub.go":  stubSource,
		"tools.go": validToolsSource,
	})
	if err := run(options{dir: dir, pkg: "agent", out: "zz_mcp_tools.gen.go"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "zz_mcp_tools.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	alpha := strings.Index(output, `s.readOnlySpec("alpha"`)
	beta := strings.Index(output, `s.writeSpec("beta"`)
	if alpha < 0 || beta < 0 {
		t.Fatalf("generated output missing tools:\n%s", output)
	}
	if alpha > beta {
		t.Fatalf("tool order wrong: alpha=%d beta=%d\n%s", alpha, beta, output)
	}
	for _, want := range []string{
		`s.toolAlpha`,
		`schemaEmpty`,
		`agentConstant.DomainMod`,
		`s.toolBeta`,
		`"第二个工具"`,
		`true, schemaEmpty`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("generated output missing %q:\n%s", want, output)
		}
	}
}

func TestRunIsIdempotent(t *testing.T) {
	dir := writeSourceFiles(t, map[string]string{
		"stub.go":  stubSource,
		"tools.go": validToolsSource,
	})
	opts := options{dir: dir, pkg: "agent", out: "zz_mcp_tools.gen.go"}
	if err := run(opts); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "zz_mcp_tools.gen.go")
	first, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := run(opts); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("second generation changed output")
	}
}

func TestRunRespectsOrderFlag(t *testing.T) {
	alpha := strings.Replace(validToolsSource, validToolsSource[strings.Index(validToolsSource, "// @mcp:tool\n// @mcp:name beta"):], "", 1)
	beta := `package agent

import (
	"context"
	"encoding/json"
)

// @mcp:tool
// @mcp:name beta
// @mcp:description 第二个工具
// @mcp:domain mod
// @mcp:access write
// @mcp:destructive false
// @mcp:schema schemaEmpty
func (s *AgentService) toolBeta(ctx context.Context, args json.RawMessage) (any, error) {
	return nil, nil
}
`
	dir := writeSourceFiles(t, map[string]string{
		"stub.go": stubSource,
		"a.go":    alpha,
		"b.go":    beta,
	})
	if err := run(options{dir: dir, pkg: "agent", out: "zz_mcp_tools.gen.go", order: []string{"b.go", "a.go"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "zz_mcp_tools.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	alphaIndex := strings.Index(output, `"alpha"`)
	betaIndex := strings.Index(output, `"beta"`)
	if alphaIndex < 0 || betaIndex < 0 || betaIndex > alphaIndex {
		t.Fatalf("order flag ignored:\n%s", output)
	}
}

func TestRunValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(files map[string]string)
		wantMsg string
	}{
		{
			name: "missing name",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "// @mcp:name alpha\n", "", 1)
			},
			wantMsg: "缺少 @mcp:name",
		},
		{
			name: "duplicate name",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "// @mcp:name beta", "// @mcp:name alpha", 1)
			},
			wantMsg: "重复",
		},
		{
			name: "unannotated tool method",
			mutate: func(files map[string]string) {
				files["tools.go"] += `
func (s *AgentService) toolHidden(ctx context.Context, args json.RawMessage) (any, error) {
	return nil, nil
}
`
			},
			wantMsg: "未标注 @mcp:tool",
		},
		{
			name: "exported method",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "toolAlpha", "ToolAlpha", 1)
			},
			wantMsg: "必须未导出",
		},
		{
			name: "bad signature",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "func (s *AgentService) toolAlpha(ctx context.Context, args json.RawMessage)", "func (s *AgentService) toolAlpha(args json.RawMessage)", 1)
			},
			wantMsg: "两个参数",
		},
		{
			name: "write missing destructive",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "// @mcp:destructive true\n", "", 1)
			},
			wantMsg: "@mcp:destructive",
		},
		{
			name: "missing schema variable",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "// @mcp:schema schemaEmpty\nfunc (s *AgentService) toolAlpha", "// @mcp:schema schemaMissing\nfunc (s *AgentService) toolAlpha", 1)
			},
			wantMsg: "不存在",
		},
		{
			name: "read access wrong domain",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "// @mcp:name alpha\n// @mcp:description 第一个工具\n// @mcp:domain read", "// @mcp:name alpha\n// @mcp:description 第一个工具\n// @mcp:domain mod", 1)
			},
			wantMsg: "@mcp:access read",
		},
		{
			name: "unknown tag",
			mutate: func(files map[string]string) {
				files["tools.go"] = strings.Replace(files["tools.go"], "// @mcp:name alpha\n", "// @mcp:name alpha\n// @mcp:oops value\n", 1)
			},
			wantMsg: "未知的 @mcp 标签",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			files := map[string]string{
				"stub.go":  stubSource,
				"tools.go": validToolsSource,
			}
			testCase.mutate(files)
			dir := writeSourceFiles(t, files)
			outPath := filepath.Join(dir, "zz_mcp_tools.gen.go")
			if err := os.WriteFile(outPath, []byte("old-content"), 0o644); err != nil {
				t.Fatal(err)
			}
			err := run(options{dir: dir, pkg: "agent", out: "zz_mcp_tools.gen.go"})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", testCase.wantMsg)
			}
			if !strings.Contains(err.Error(), testCase.wantMsg) {
				t.Fatalf("error %q does not contain %q", err.Error(), testCase.wantMsg)
			}
			if !strings.Contains(err.Error(), "tools.go:") {
				t.Fatalf("error lacks source location: %q", err.Error())
			}
			content, readErr := os.ReadFile(outPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(content) != "old-content" {
				t.Fatalf("failed run overwrote output: %q", string(content))
			}
		})
	}
}

func TestRunPackageMismatch(t *testing.T) {
	dir := writeSourceFiles(t, map[string]string{
		"stub.go":  stubSource,
		"tools.go": validToolsSource,
	})
	err := run(options{dir: dir, pkg: "other", out: "zz_mcp_tools.gen.go"})
	if err == nil || !strings.Contains(err.Error(), "包名不匹配") {
		t.Fatalf("expected package mismatch error, got %v", err)
	}
}
