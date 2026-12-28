package main

// 文件职责：覆盖 MCP 工具生成器的业务契约解析、Schema 组装、绑定校验与幂等生成。
// 使用：go test ./cmd/mcpgen；边界：不访问仓库真实业务文件，所有用例在临时目录构造最小 Go 源码。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// agentStubSource 职责：提供两个合法的 AgentService 手写 Handler 骨架。
// 使用：生成器测试的公共 Agent 输入；边界：不包含任何 @MCP 标签。
const agentStubSource = `package agent

import (
	"context"
	"encoding/json"
)

type AgentService struct{}

func (s *AgentService) toolAlpha(ctx context.Context, args json.RawMessage) (any, error) {
	return nil, nil
}

func (s *AgentService) toolBeta(ctx context.Context, args json.RawMessage) (any, error) {
	return nil, nil
}
`

// contractStubSource 职责：提供两个合法的业务函数工具契约。
// 使用：生成器测试的公共业务输入；边界：工具元数据全部位于业务函数注释。
const contractStubSource = `package business

type Service struct{}

// Alpha 职责：承载第一个工具契约。
// @MCP:tool
// @MCP:name alpha
// @MCP:displayName 阿尔法工具
// @MCP:description 第一个工具
// @MCP:prompt 适用场景：测试查询
// @MCP:prompt 使用规则：按真实结果回答
// @MCP:domain read
// @MCP:group system
// @MCP:access read
// @MCP:handler toolAlpha
// @MCP:param query {"type":"string","maxLength":100}
func (s *Service) Alpha() {}

// Beta 职责：承载第二个工具契约。
// @MCP:tool
// @MCP:name beta
// @MCP:displayName 贝塔工具
// @MCP:description 第二个工具
// @MCP:prompt 适用场景：测试写入
// @MCP:prompt 使用规则：确认参数后执行
// @MCP:domain mod
// @MCP:group mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolBeta
// @MCP:schema {"type":"object","properties":{"packageKey":{"type":"string","minLength":1}},"required":["packageKey"],"additionalProperties":false}
func (s *Service) Beta() {}
`

// directAgentStubSource 职责：提供只注入业务服务的 Agent 直调测试骨架。
// 使用：验证无 @MCP:handler 的只读契约生成直接调用闭包。
// 边界：不包含任何 tool* 手写 Handler 或 @MCP 标签。
const directAgentStubSource = `package agent

import business "example.com/mcpgen-test/business"

type Dependencies struct {
	Business *business.Service
}

type AgentService struct {
	Deps Dependencies
}
`

// directContractStubSource 职责：提供无 @MCP:handler 的只读直调业务契约。
// 使用：验证自由函数首参业务服务指针时生成直调闭包。
// 边界：只声明无参数查询，不包含额外转换逻辑。
const directContractStubSource = `package business

type Service struct{}

type Item struct {
	Name string ` + "`json:\"name\"`" + `
}

type ItemList struct {
	Items []Item ` + "`json:\"items\"`" + `
}

// ListItems 职责：返回测试条目列表。
// 使用：生成器直调测试。
// @MCP:tool
// @MCP:name items
// @MCP:displayName 测试条目
// @MCP:description 返回测试条目列表
// @MCP:prompt 适用场景：列出测试条目
// @MCP:prompt 使用规则：只依据真实返回结果
// @MCP:domain read
// @MCP:group system
// @MCP:access read
func ListItems(service *Service) (ItemList, error) {
	return ItemList{Items: []Item{{Name: "demo"}}}, nil
}
`

// writeTree 职责：在临时目录中写入相对路径文件并返回根目录。
// 使用：所有生成器测试构造独立目录；边界：自动创建父目录。
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// defaultOptions 职责：返回测试用生成参数。
// 使用：正常流程用例；边界：Agent 目录为 agent，业务契约目录为 business。
func defaultOptions(root string) options {
	return options{
		dir:          filepath.Join(root, "agent"),
		pkg:          "agent",
		out:          "zz_mcp_tools.gen.go",
		contractDirs: []string{filepath.Join(root, "business")},
	}
}

// TestRunGeneratesToolsFromBusinessContracts 职责：校验生成器从业务注释生成元数据与 Schema，并按工具名稳定排序。
// 使用：go test ./cmd/mcpgen 执行。
// 边界：只验证临时目录中的最小源码，不读取仓库真实业务包。
func TestRunGeneratesToolsFromBusinessContracts(t *testing.T) {
	root := writeTree(t, map[string]string{
		"agent/stub.go":         agentStubSource,
		"business/contracts.go": contractStubSource,
	})
	if err := run(defaultOptions(root)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "agent", "zz_mcp_tools.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	alpha := strings.Index(output, `readOnlySpec(toolMeta{Name: "alpha"`)
	beta := strings.Index(output, `writeSpec(toolMeta{Name: "beta"`)
	if alpha < 0 || beta < 0 {
		t.Fatalf("generated output missing tools:\n%s", output)
	}
	if alpha > beta {
		t.Fatalf("tool order should be sorted by name: alpha=%d beta=%d\n%s", alpha, beta, output)
	}
	for _, want := range []string{
		`s.toolAlpha`,
		`s.toolBeta`,
		`agentConstant.DomainMod`,
		`DisplayName: "阿尔法工具"`,
		`Prompt: "适用场景：测试查询\n使用规则：按真实结果回答"`,
		`"第一个工具"`,
		`\"query\":{\"maxLength\":100,\"type\":\"string\"}`,
		`\"additionalProperties\":false`,
		`true, json.RawMessage`,
		`\"packageKey\":{\"minLength\":1,\"type\":\"string\"}`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("generated output missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "schema") {
		t.Fatalf("generated output should inline schemas instead of referencing schema variables:\n%s", output)
	}
}

// TestRunGeneratesDirectCallAdapter 职责：校验无 @MCP:handler 的只读契约生成业务直调闭包。
// 使用：确保简单只读工具不再需要 Agent 手写 Handler。
// 边界：只检查生成代码结构与依赖字段映射，不编译真实业务包。
func TestRunGeneratesDirectCallAdapter(t *testing.T) {
	root := writeTree(t, map[string]string{
		"go.mod":                "module example.com/mcpgen-test\n\ngo 1.25.0\n",
		"agent/stub.go":         directAgentStubSource,
		"business/contracts.go": directContractStubSource,
	})
	if err := run(defaultOptions(root)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "agent", "zz_mcp_tools.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	for _, want := range []string{
		`s.readOnlySpec(toolMeta{Name: "items"`,
		`business.ListItems(s.Deps.Business)`,
		`s.Deps.Business == nil`,
		`errors.New("业务服务不可用")`,
		`agentToolkit.Decode(args, &struct{}{})`,
		`business "example.com/mcpgen-test/business"`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("generated output missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "s.tool") {
		t.Fatalf("direct-call contract should not reference handwritten handler:\n%s", output)
	}
}

// TestRunSupportsCommunityDomain 职责：校验只读与写入契约均可使用 community 权限域。
// 使用：回归论坛只读查询与回复写入统一受 AllowCommunity 开关控制。
// 边界：只验证生成输出与导入，不编译真实业务包。
func TestRunSupportsCommunityDomain(t *testing.T) {
	files := map[string]string{
		"agent/stub.go":         agentStubSource,
		"business/contracts.go": contractStubSource,
	}
	files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:domain read", "// @MCP:domain community", 1)
	files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:domain mod", "// @MCP:domain community", 1)
	root := writeTree(t, files)
	if err := run(defaultOptions(root)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "agent", "zz_mcp_tools.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	for _, want := range []string{
		`agentConstant "DysonSphereBox/constant/agent"`,
		`s.readOnlyDomainSpec(toolMeta{Name: "alpha", DisplayName: "阿尔法工具", Description: "第一个工具", Group: "system"`,
		`agentConstant.DomainCommunity,`,
		`s.writeSpec(toolMeta{Name: "beta", DisplayName: "贝塔工具", Description: "第二个工具", Group: "mod"`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("generated output missing %q:\n%s", want, output)
		}
	}
}

// TestRunIsIdempotent 职责：校验重复生成结果完全一致。
// 使用：回归生成器输出稳定性。
// 边界：只比较同一输入的两次输出，不验证业务语义。
func TestRunIsIdempotent(t *testing.T) {
	root := writeTree(t, map[string]string{
		"agent/stub.go":         agentStubSource,
		"business/contracts.go": contractStubSource,
	})
	opts := defaultOptions(root)
	if err := run(opts); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(root, "agent", "zz_mcp_tools.gen.go")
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

// TestRunValidationErrors 职责：覆盖契约标签、Schema、Handler 绑定与 Agent 层越界声明等错误场景。
// 使用：确保生成器诊断带位置且失败时不覆盖旧输出。
// 边界：只覆盖最小契约样例，不模拟真实业务包编译。
func TestRunValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(files map[string]string)
		wantMsg string
		wantLoc string
	}{
		{
			name: "invalid group",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "@MCP:group system", "@MCP:group unknown", 1)
			},
			wantMsg: "@MCP:group",
			wantLoc: "contracts.go:",
		},
		{
			name: "missing name",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name alpha\n", "", 1)
			},
			wantMsg: "缺少 @MCP:name",
			wantLoc: "contracts.go:",
		},
		{
			name: "duplicate name",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name beta", "// @MCP:name alpha", 1)
			},
			wantMsg: "重复",
			wantLoc: "contracts.go:",
		},
		{
			name: "missing handler tag",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:handler toolBeta\n", "", 1)
			},
			wantMsg: "缺少 @MCP:handler",
			wantLoc: "contracts.go:",
		},
		{
			name: "direct call with params unsupported",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:handler toolAlpha\n", "", 1)
			},
			wantMsg: "暂不支持输入参数",
			wantLoc: "contracts.go:",
		},
		{
			name: "handler not found",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "@MCP:handler toolAlpha", "@MCP:handler toolMissing", 1)
			},
			wantMsg: "不存在",
			wantLoc: "contracts.go:",
		},
		{
			name: "unbound handler",
			mutate: func(files map[string]string) {
				files["agent/stub.go"] += `
func (s *AgentService) toolHidden(ctx context.Context, args json.RawMessage) (any, error) {
	return nil, nil
}
`
			},
			wantMsg: "未被任何业务函数",
			wantLoc: "stub.go:",
		},
		{
			name: "duplicate handler binding",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "@MCP:handler toolBeta", "@MCP:handler toolAlpha", 1)
			},
			wantMsg: "已被",
			wantLoc: "contracts.go:",
		},
		{
			name: "agent annotation forbidden",
			mutate: func(files map[string]string) {
				files["agent/stub.go"] = strings.Replace(files["agent/stub.go"],
					"func (s *AgentService) toolAlpha(",
					"// @MCP:tool\n// @MCP:name alpha\nfunc (s *AgentService) toolAlpha(", 1)
			},
			wantMsg: "Agent 层禁止",
			wantLoc: "stub.go:",
		},
		{
			name: "agent inline annotation forbidden",
			mutate: func(files map[string]string) {
				files["agent/stub.go"] = strings.Replace(files["agent/stub.go"],
					"type AgentService struct{}",
					"// @mcp:tool 位于任意位置的标签也必须被拒绝。\ntype AgentService struct{}", 1)
			},
			wantMsg: "Agent 层禁止",
			wantLoc: "stub.go:",
		},
		{
			name: "agent prose annotation forbidden",
			mutate: func(files map[string]string) {
				files["agent/stub.go"] = strings.Replace(files["agent/stub.go"],
					"type AgentService struct{}",
					"// 文档中嵌入 @MCP:name 也必须被拒绝。\ntype AgentService struct{}", 1)
			},
			wantMsg: "Agent 层禁止",
			wantLoc: "stub.go:",
		},
		{
			name: "bad handler signature",
			mutate: func(files map[string]string) {
				files["agent/stub.go"] = strings.Replace(files["agent/stub.go"],
					"func (s *AgentService) toolAlpha(ctx context.Context, args json.RawMessage) (any, error)",
					"func (s *AgentService) toolAlpha(args json.RawMessage) (any, error)", 1)
			},
			wantMsg: "两个参数",
			wantLoc: "stub.go:",
		},
		{
			name: "write missing destructive",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:destructive true\n", "", 1)
			},
			wantMsg: "@MCP:destructive",
			wantLoc: "contracts.go:",
		},
		{
			name: "invalid param json",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], `@MCP:param query {"type":"string","maxLength":100}`, `@MCP:param query {bad}`, 1)
			},
			wantMsg: "不是合法 JSON",
			wantLoc: "contracts.go:",
		},
		{
			name: "required unknown param",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:param query", "// @MCP:required missing\n// @MCP:param query", 1)
			},
			wantMsg: "未声明",
			wantLoc: "contracts.go:",
		},
		{
			name: "schema conflicts with param",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:param query", "// @MCP:schema {\"type\":\"object\"}\n// @MCP:param query", 1)
			},
			wantMsg: "不能与",
			wantLoc: "contracts.go:",
		},
		{
			name: "read access wrong domain",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:domain read", "// @MCP:domain mod", 1)
			},
			wantMsg: "@MCP:access read",
			wantLoc: "contracts.go:",
		},
		{
			name: "unknown tag",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name alpha\n", "// @MCP:name alpha\n// @MCP:oops value\n", 1)
			},
			wantMsg: "未知的 @MCP 标签",
			wantLoc: "contracts.go:",
		},
		{
			name: "missing displayName",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:displayName 阿尔法工具\n", "", 1)
			},
			wantMsg: "缺少 @MCP:displayName",
			wantLoc: "contracts.go:",
		},
		{
			name: "missing prompt",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:prompt 适用场景：测试查询\n// @MCP:prompt 使用规则：按真实结果回答\n", "", 1)
			},
			wantMsg: "缺少 @MCP:prompt",
			wantLoc: "contracts.go:",
		},
		{
			name: "invalid hidden",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name alpha\n", "// @MCP:name alpha\n// @MCP:hidden maybe\n", 1)
			},
			wantMsg: "@MCP:hidden",
			wantLoc: "contracts.go:",
		},
		{
			name: "unknown dependency",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name alpha\n", "// @MCP:name alpha\n// @MCP:depends missing_tool\n", 1)
			},
			wantMsg: "不存在的工具",
			wantLoc: "contracts.go:",
		},
		{
			name: "self dependency",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name alpha\n", "// @MCP:name alpha\n// @MCP:depends alpha\n", 1)
			},
			wantMsg: "不能依赖自身",
			wantLoc: "contracts.go:",
		},
		{
			name: "dependency on hidden tool",
			mutate: func(files map[string]string) {
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name beta\n", "// @MCP:name beta\n// @MCP:hidden true\n", 1)
				files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name alpha\n", "// @MCP:name alpha\n// @MCP:depends beta\n", 1)
			},
			wantMsg: "不能声明依赖隐藏工具",
			wantLoc: "contracts.go:",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			files := map[string]string{
				"agent/stub.go":         agentStubSource,
				"business/contracts.go": contractStubSource,
			}
			testCase.mutate(files)
			root := writeTree(t, files)
			outPath := filepath.Join(root, "agent", "zz_mcp_tools.gen.go")
			if err := os.WriteFile(outPath, []byte("old-content"), 0o644); err != nil {
				t.Fatal(err)
			}
			err := run(defaultOptions(root))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", testCase.wantMsg)
			}
			if !strings.Contains(err.Error(), testCase.wantMsg) {
				t.Fatalf("error %q does not contain %q", err.Error(), testCase.wantMsg)
			}
			if !strings.Contains(err.Error(), testCase.wantLoc) {
				t.Fatalf("error lacks source location %q: %q", testCase.wantLoc, err.Error())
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

// TestRunPackageMismatch 职责：校验 Agent 目录包名不匹配时报错。
// 使用：防止生成文件写入错误包。
// 边界：只验证包名校验分支。
func TestRunPackageMismatch(t *testing.T) {
	root := writeTree(t, map[string]string{
		"agent/stub.go":         agentStubSource,
		"business/contracts.go": contractStubSource,
	})
	opts := defaultOptions(root)
	opts.pkg = "other"
	err := run(opts)
	if err == nil || !strings.Contains(err.Error(), "包名不匹配") {
		t.Fatalf("expected package mismatch error, got %v", err)
	}
}

// TestRunRendersHiddenAndDependencyMetadata 职责：校验 depends 与 hidden 标签写入生成元数据。
// 使用：生成器回归测试；边界：只验证生成文本包含对应字段，不编译真实业务包。
func TestRunRendersHiddenAndDependencyMetadata(t *testing.T) {
	t.Run("depends", func(t *testing.T) {
		files := map[string]string{
			"agent/stub.go":         agentStubSource,
			"business/contracts.go": contractStubSource,
		}
		files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name alpha\n", "// @MCP:name alpha\n// @MCP:depends beta\n", 1)
		root := writeTree(t, files)
		if err := run(defaultOptions(root)); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(root, "agent", "zz_mcp_tools.gen.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `Dependencies: []string{"beta"}`) {
			t.Fatalf("generated output missing dependency metadata:\n%s", data)
		}
	})
	t.Run("hidden", func(t *testing.T) {
		files := map[string]string{
			"agent/stub.go":         agentStubSource,
			"business/contracts.go": contractStubSource,
		}
		files["business/contracts.go"] = strings.Replace(files["business/contracts.go"], "// @MCP:name beta\n", "// @MCP:name beta\n// @MCP:hidden true\n", 1)
		root := writeTree(t, files)
		if err := run(defaultOptions(root)); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(root, "agent", "zz_mcp_tools.gen.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "Hidden: true") {
			t.Fatalf("generated output missing hidden metadata:\n%s", data)
		}
	})
}

// TestRunRequiresContractDirs 职责：校验未提供业务契约目录时拒绝生成。
// 使用：防止命令行漏传业务目录时生成空注册表。
// 边界：只验证参数校验分支。
func TestRunRequiresContractDirs(t *testing.T) {
	root := writeTree(t, map[string]string{"agent/stub.go": agentStubSource})
	opts := defaultOptions(root)
	opts.contractDirs = nil
	err := run(opts)
	if err == nil || !strings.Contains(err.Error(), "-contract-dirs") {
		t.Fatalf("expected contract dirs error, got %v", err)
	}
}
