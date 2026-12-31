package main

// 文件职责：按构建条件扫描注册表和契约目录。使用：命令行通过 run 组织流程。边界：校验全部通过后才原子写盘。

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// options 职责：保存生成器运行参数。
// 使用：由命令行解析；边界：不包含运行期状态。
type options struct {
	dir          string
	pkg          string
	out          string
	contractDirs []string
}

// diagnostic 职责：描述一条带源码位置的生成诊断。
// 使用：诊断聚合与错误输出；边界：pos 不可用时仅输出消息。
type diagnostic struct {
	pos token.Position
	msg string
}

// diagnosticList 职责：聚合多条诊断并实现 error。
// 使用：run 返回；边界：每条诊断按“文件:行: 消息”输出。
type diagnosticList []diagnostic

// Error 职责：返回按行拼接的诊断文本。
// 使用：main 打印错误；边界：不包含堆栈信息。
func (list diagnosticList) Error() string {
	var builder strings.Builder
	for index, item := range list {
		if index > 0 {
			builder.WriteByte('\n')
		}
		if item.pos.IsValid() {
			fmt.Fprintf(&builder, "%s:%d: %s", item.pos.Filename, item.pos.Line, item.msg)
		} else {
			builder.WriteString(item.msg)
		}
	}
	return builder.String()
}

// scannedPackage 职责：保存一个包的扫描结果与位置映射。
// 使用：run 传给契约或 Handler 收集逻辑；边界：fset 仅用于 AST 位置转换与诊断输出。
type scannedPackage struct {
	dir        string
	importPath string
	fset       *token.FileSet
	files      []*ast.File
}

// toolRecord 职责：描述一个经校验的 MCP 工具契约。
// 使用：renderSource；边界：字段均为生成注册代码所需的最小元数据。
type toolRecord struct {
	Name         string
	DisplayName  string
	Description  string
	Group        string
	Domain       string
	Prompt       string
	Dependencies []string
	Hidden       bool
	ReadOnly     bool
	Destructive  bool
	Schema       string
	Handler      string
	Adapter      string // 领域字段与导出适配器调用表达式。
	Pos          token.Position
	// 只有直调业务函数需要在生成代码中引入原包。
	ContractPackage    string
	ContractImportPath string
	// Direct/DirectServiceType/DirectServiceField/DirectStyle/DirectCallable 描述由生成器生成的业务直调闭包。
	Direct             bool
	DirectServiceType  string
	DirectServiceField string
	DirectStyle        string
	DirectCallable     string
}

// mcpTag 职责：描述一条解析后的 @MCP 注释标签。
// 使用：解析属性键值并校验契约；边界：诊断位置取所属函数。
type mcpTag struct {
	key   string
	value string
}

// run 职责：执行完整生成流程：扫描、校验、渲染与原子写盘。
// 使用：命令行；边界：任一诊断或渲染/写盘失败都返回错误，且不覆盖旧输出。
func run(opts options) error {
	if strings.TrimSpace(opts.pkg) == "" {
		return diagnosticList{{msg: "-pkg 不能为空"}}
	}
	contractDirs := make([]string, 0, len(opts.contractDirs))
	for _, dir := range opts.contractDirs {
		if trimmed := strings.TrimSpace(dir); trimmed != "" {
			contractDirs = append(contractDirs, trimmed)
		}
	}
	if len(contractDirs) == 0 {
		return diagnosticList{{msg: "-contract-dirs 不能为空"}}
	}
	moduleRoot, modulePath := findModule(opts.dir)
	registry, diags := scanPackage(opts.dir, opts.pkg, true)
	if len(diags) > 0 {
		return diags
	}
	if moduleRoot != "" {
		registry.importPath = resolveImportPath(moduleRoot, modulePath, opts.dir)
	}
	contracts := make([]*scannedPackage, 0, len(contractDirs))
	for _, dir := range contractDirs {
		pkg, scanDiags := scanPackage(dir, "", false)
		diags = append(diags, scanDiags...)
		if pkg != nil {
			if moduleRoot != "" {
				pkg.importPath = resolveImportPath(moduleRoot, modulePath, dir)
			}
			contracts = append(contracts, pkg)
		}
	}
	if len(diags) > 0 {
		return diags
	}

	handlers, handlerDiags := collectHandlers(registry)
	diags = append(diags, handlerDiags...)
	dependencies := collectDependencies(registry)
	records, contractDiags := collectContracts(contracts)
	diags = append(diags, contractDiags...)
	diags = append(diags, validateDependencies(records)...)
	diags = append(diags, bindHandlers(records, handlers, dependencies)...)
	if len(diags) > 0 {
		return diags
	}
	source, err := renderSource(opts.pkg, records)
	if err != nil {
		return err
	}
	return writeAtomic(resolveOutPath(opts.dir, opts.out), source)
}

// resolveOutPath 职责：解析输出路径。
// 使用：run 写盘前调用；边界：绝对路径直接使用，否则相对注册表目录。
func resolveOutPath(dir, out string) string {
	if filepath.IsAbs(out) {
		return out
	}
	return filepath.Join(dir, out)
}

// findModule 职责：从给定目录向上查找 go.mod 并返回模块根目录与模块路径。
// 使用：run 启动扫描前调用。
// 边界：找不到 go.mod 时返回空字符串，不阻止仅使用手写 Handler 的生成场景。
func findModule(dir string) (string, string) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", ""
	}
	current := absolute
	for {
		content, readErr := os.ReadFile(filepath.Join(current, "go.mod"))
		if readErr == nil {
			for _, line := range strings.Split(string(content), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "module ") {
					return current, strings.TrimSpace(strings.TrimPrefix(trimmed, "module "))
				}
			}
			return "", ""
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", ""
		}
		current = parent
	}
}

// resolveImportPath 职责：把目录解析为 Go 导入路径。
// 使用：run 扫描 Agent 与业务包后调用。
// 边界：目录不在模块根内或模块信息缺失时返回空字符串。
func resolveImportPath(moduleRoot, modulePath, dir string) string {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	relative, err := filepath.Rel(moduleRoot, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ""
	}
	if relative == "." {
		return modulePath
	}
	return modulePath + "/" + filepath.ToSlash(relative)
}

// scanPackage 职责：读取并解析目录中的普通 Go 文件。
// 使用：run 分别扫描工具域与业务契约包；边界：只接收当前构建下可见的手写生产文件；requirePackage 非空时校验包名。
func scanPackage(dir, requirePackage string, requireMatch bool) (*scannedPackage, diagnosticList) {
	var diags diagnosticList
	entries, err := os.ReadDir(dir)
	if err != nil {
		diags = append(diags, diagnostic{msg: fmt.Sprintf("读取目录 %s 失败：%v", dir, err)})
		return nil, diags
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, ".gen.go") || strings.HasPrefix(name, ".") {
			continue
		}
		matched, matchErr := build.Default.MatchFile(dir, name)
		if matchErr != nil {
			diags = append(diags, diagnostic{msg: fmt.Sprintf("检查构建约束 %s 失败：%v", name, matchErr)})
			continue
		}
		if !matched {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		diags = append(diags, diagnostic{msg: fmt.Sprintf("目录 %s 中没有可扫描的 Go 文件", dir)})
		return nil, diags
	}

	fset := token.NewFileSet()
	result := &scannedPackage{dir: dir, fset: fset}
	for _, name := range names {
		fullPath := filepath.Join(dir, name)
		content, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			diags = append(diags, diagnostic{msg: fmt.Sprintf("读取 %s 失败：%v", name, readErr)})
			continue
		}
		file, parseErr := parser.ParseFile(fset, fullPath, content, parser.ParseComments)
		if parseErr != nil {
			diags = append(diags, diagnostic{msg: fmt.Sprintf("解析 %s 失败：%v", name, parseErr)})
			continue
		}
		if requireMatch {
			actual := ""
			if file.Name != nil {
				actual = file.Name.Name
			}
			if actual != requirePackage {
				diags = append(diags, diagnostic{
					pos: fset.Position(file.Name.Pos()),
					msg: fmt.Sprintf("包名不匹配：文件为 %q，期望 %q", actual, requirePackage),
				})
				continue
			}
		}
		result.files = append(result.files, file)
	}
	if len(result.files) == 0 && len(diags) == 0 {
		diags = append(diags, diagnostic{msg: fmt.Sprintf("目录 %s 中没有成功解析的 Go 文件", dir)})
	}
	return result, diags
}
