package main

// 文件职责：扫描目标 Go 包，解析方法注释并提取 MCP 工具声明。
// 使用：run 调用 scanSources 与 collectTools；边界：只做 AST 解析与标签提取，不写文件。

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// options 保存生成器运行参数。
// 使用：main 与测试构造；边界：不包含运行期状态。
type options struct {
	dir   string
	pkg   string
	out   string
	order []string
}

// diagnostic 描述一条带源码位置的生成诊断。
// 使用：诊断聚合与错误输出；边界：pos 不可用时仅输出消息。
type diagnostic struct {
	pos token.Position
	msg string
}

// diagnosticList 聚合多条诊断并实现 error。
// 使用：run 返回；边界：每条诊断按“文件:行: 消息”输出。
type diagnosticList []diagnostic

// Error 返回按行拼接的诊断文本。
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

// parsedFile 保存单个源文件的 AST 与文件名。
// 使用：collectTools；边界：只保存普通 Go 文件，跳过测试与生成文件。
type parsedFile struct {
	name string
	file *ast.File
}

// scannedSources 保存扫描结果与统一的位置映射。
// 使用：run 传给 collectTools；边界：fset 仅用于把 AST 位置转换为文件名与行号。
type scannedSources struct {
	fset  *token.FileSet
	files []*parsedFile
	vars  map[string]token.Position
}

// toolRecord 描述一个经校验的 MCP 工具声明。
// 使用：renderSource；边界：字段均为生成注册代码所需的最小元数据。
type toolRecord struct {
	Method      string
	Name        string
	Description string
	Domain      string
	ReadOnly    bool
	Destructive bool
	Schema      string
	Pos         token.Position
}

// knownTags 列出支持解析的 @mcp 标签。
// 使用：标签校验；边界：summary/when/exclude 为后续描述增强预留，当前不参与生成。
var knownTags = map[string]bool{
	"tool":        true,
	"name":        true,
	"description": true,
	"domain":      true,
	"access":      true,
	"destructive": true,
	"schema":      true,
	"summary":     true,
	"when":        true,
	"exclude":     true,
}

// run 执行完整生成流程：扫描、校验、渲染与原子写盘。
// 使用：main 与测试；边界：任一诊断或渲染/写盘失败都返回错误，且不覆盖旧输出。
func run(opts options) error {
	if strings.TrimSpace(opts.pkg) == "" {
		return diagnosticList{{msg: "-pkg 不能为空"}}
	}
	sources, diags := scanSources(opts.dir, opts.pkg, opts.order)
	if len(diags) > 0 {
		return diags
	}
	records, more := collectTools(sources)
	diags = append(diags, more...)
	if len(diags) > 0 {
		return diags
	}
	source, err := renderSource(opts.pkg, records)
	if err != nil {
		return err
	}
	return writeAtomic(resolveOutPath(opts.dir, opts.out), source)
}

// resolveOutPath 解析输出路径。
// 使用：run 写盘前调用；边界：绝对路径直接使用，否则相对扫描目录。
func resolveOutPath(dir, out string) string {
	if filepath.IsAbs(out) {
		return out
	}
	return filepath.Join(dir, out)
}

// scanSources 按顺序读取并解析目录中的普通 Go 文件，同时收集包级变量名。
// 使用：run；边界：跳过 _test.go、*.gen.go、隐藏文件及构建约束不匹配的文件。
func scanSources(dir, pkg string, order []string) (*scannedSources, diagnosticList) {
	var diags diagnosticList
	entries, err := os.ReadDir(dir)
	if err != nil {
		diags = append(diags, diagnostic{msg: fmt.Sprintf("读取目录 %s 失败：%v", dir, err)})
		return nil, diags
	}
	discovered := make(map[string]bool)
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
		discovered[name] = true
		names = append(names, name)
	}
	sort.Strings(names)

	ordered := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range order {
		if name == "" || seen[name] {
			continue
		}
		if !discovered[name] {
			diags = append(diags, diagnostic{msg: fmt.Sprintf("-order 指定的文件不存在或不可扫描：%s", name)})
			continue
		}
		ordered = append(ordered, name)
		seen[name] = true
	}
	for _, name := range names {
		if !seen[name] {
			ordered = append(ordered, name)
		}
	}

	fset := token.NewFileSet()
	result := &scannedSources{fset: fset, vars: make(map[string]token.Position)}
	for _, name := range ordered {
		content, readErr := os.ReadFile(filepath.Join(dir, name))
		if readErr != nil {
			diags = append(diags, diagnostic{msg: fmt.Sprintf("读取 %s 失败：%v", name, readErr)})
			continue
		}
		file, parseErr := parser.ParseFile(fset, name, content, parser.ParseComments)
		if parseErr != nil {
			diags = append(diags, diagnostic{msg: fmt.Sprintf("解析 %s 失败：%v", name, parseErr)})
			continue
		}
		if file.Name == nil || file.Name.Name != pkg {
			actual := ""
			if file.Name != nil {
				actual = file.Name.Name
			}
			diags = append(diags, diagnostic{
				pos: fset.Position(file.Name.Pos()),
				msg: fmt.Sprintf("包名不匹配：文件为 %q，期望 %q", actual, pkg),
			})
			continue
		}
		result.files = append(result.files, &parsedFile{name: name, file: file})
		collectPackageVars(fset, file, result.vars)
	}
	return result, diags
}

// collectPackageVars 收集文件顶层 var 声明名称及位置。
// 使用：验证 @mcp:schema 引用；边界：不解析局部变量、常量或函数。
func collectPackageVars(fset *token.FileSet, file *ast.File, vars map[string]token.Position) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, ident := range valueSpec.Names {
				if ident.Name == "_" {
					continue
				}
				if _, exists := vars[ident.Name]; !exists {
					vars[ident.Name] = fset.Position(ident.Pos())
				}
			}
		}
	}
}

// collectTools 遍历带 *AgentService 接收者的方法并校验工具声明。
// 使用：run；边界：未标注 @mcp:tool 的 tool* 方法视为错误，避免静默漏注册。
func collectTools(sources *scannedSources) ([]toolRecord, diagnosticList) {
	var diags diagnosticList
	var records []toolRecord
	namePositions := make(map[string]token.Position)
	for _, parsed := range sources.files {
		imports := collectImports(parsed.file)
		for _, decl := range parsed.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil {
				continue
			}
			if !isAgentServiceReceiver(fn) {
				continue
			}
			location := sources.fset.Position(fn.Pos())
			tags, hasAny, tagDiags := parseMCPTags(fn.Doc)
			for _, msg := range tagDiags {
				diags = append(diags, diagnostic{pos: location, msg: msg})
			}
			_, isTool := tags["tool"]
			if !isTool {
				if hasAny {
					diags = append(diags, diagnostic{pos: location, msg: "存在 @mcp 标签但缺少 @mcp:tool"})
				} else if strings.HasPrefix(fn.Name.Name, "tool") {
					diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("方法 %s 以 tool 开头但未标注 @mcp:tool", fn.Name.Name)})
				}
				continue
			}
			for key := range tags {
				if !knownTags[key] {
					diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("未知的 @mcp 标签：@mcp:%s", key)})
				}
			}
			record, ok := buildRecord(fn, tags, sources.vars, imports, location, &diags)
			if !ok {
				continue
			}
			if previous, exists := namePositions[record.Name]; exists {
				diags = append(diags, diagnostic{
					pos: location,
					msg: fmt.Sprintf("工具名 %q 重复，已在 %s:%d 声明", record.Name, previous.Filename, previous.Line),
				})
				continue
			}
			namePositions[record.Name] = location
			records = append(records, record)
		}
	}
	return records, diags
}

// isAgentServiceReceiver 判断方法接收者是否为 *AgentService。
// 使用：collectTools 过滤目标方法；边界：仅接受指针接收者。
func isAgentServiceReceiver(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return false
	}
	star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	ident, ok := star.X.(*ast.Ident)
	return ok && ident.Name == "AgentService"
}

// collectImports 收集文件的导入路径到本地名称映射。
// 使用：签名校验识别 context.Context 与 json.RawMessage；边界：忽略空导入与点导入。
func collectImports(file *ast.File) map[string]string {
	imports := make(map[string]string)
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		local := path[strings.LastIndex(path, "/")+1:]
		if spec.Name != nil {
			local = spec.Name.Name
		}
		if local == "" || local == "_" || local == "." {
			continue
		}
		imports[path] = local
	}
	return imports
}

// parseMCPTags 从函数注释组提取 @mcp 标签。
// 使用：collectTools；边界：重复或空键标签作为诊断返回，非 @mcp 注释忽略。
func parseMCPTags(doc *ast.CommentGroup) (map[string]string, bool, []string) {
	tags := make(map[string]string)
	var msgs []string
	hasAny := false
	if doc == nil {
		return tags, false, msgs
	}
	for _, comment := range doc.List {
		text := strings.TrimSpace(comment.Text)
		switch {
		case strings.HasPrefix(text, "//"):
			text = strings.TrimSpace(strings.TrimPrefix(text, "//"))
		case strings.HasPrefix(text, "/*"):
			text = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/"))
		default:
			continue
		}
		if !strings.HasPrefix(text, "@mcp:") {
			continue
		}
		hasAny = true
		rest := strings.TrimPrefix(text, "@mcp:")
		key := rest
		value := ""
		if index := strings.IndexAny(rest, " \t"); index >= 0 {
			key = rest[:index]
			value = strings.TrimSpace(rest[index+1:])
		}
		key = strings.TrimSpace(key)
		if key == "" {
			msgs = append(msgs, "无效的 @mcp 标签（缺少键名）")
			continue
		}
		if _, exists := tags[key]; exists {
			msgs = append(msgs, fmt.Sprintf("重复的 @mcp:%s 标签", key))
			continue
		}
		tags[key] = value
	}
	return tags, hasAny, msgs
}

// buildRecord 校验单个工具声明并构造记录。
// 使用：collectTools；边界：校验失败时追加诊断并返回 false。
func buildRecord(fn *ast.FuncDecl, tags map[string]string, vars map[string]token.Position, imports map[string]string, location token.Position, diags *diagnosticList) (toolRecord, bool) {
	before := len(*diags)
	method := fn.Name.Name
	if ast.IsExported(method) {
		*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("工具方法 %s 必须未导出，避免扩大 Wails 绑定面", method)})
		return toolRecord{}, false
	}
	if msg := validateSignature(fn, imports); msg != "" {
		*diags = append(*diags, diagnostic{pos: location, msg: msg})
		return toolRecord{}, false
	}
	name := strings.TrimSpace(tags["name"])
	if name == "" {
		*diags = append(*diags, diagnostic{pos: location, msg: "缺少 @mcp:name"})
	} else if !validToolName(name) {
		*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("工具名 %q 必须为 snake_case（小写字母开头，仅含小写字母、数字与下划线）", name)})
	}
	description := strings.TrimSpace(tags["description"])
	if description == "" {
		*diags = append(*diags, diagnostic{pos: location, msg: "缺少 @mcp:description"})
	}
	if _, hasSummary := tags["summary"]; hasSummary && description != "" {
		*diags = append(*diags, diagnostic{pos: location, msg: "不能同时指定 @mcp:description 与 @mcp:summary"})
	}
	domain := strings.TrimSpace(tags["domain"])
	switch domain {
	case "read", "mod", "blueprint", "multiplayer":
	default:
		*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("@mcp:domain 必须为 read/mod/blueprint/multiplayer，当前为 %q", domain)})
	}
	access := strings.TrimSpace(tags["access"])
	readOnly := false
	destructive := false
	switch access {
	case "read":
		readOnly = true
		if domain != "" && domain != "read" {
			*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("@mcp:access read 要求 @mcp:domain read，当前为 %q", domain)})
		}
		if raw, exists := tags["destructive"]; exists && strings.TrimSpace(raw) != "false" {
			*diags = append(*diags, diagnostic{pos: location, msg: "只读工具的 @mcp:destructive 只能为 false 或省略"})
		}
	case "write":
		if domain == "read" {
			*diags = append(*diags, diagnostic{pos: location, msg: "@mcp:access write 不能使用 @mcp:domain read"})
		}
		raw, exists := tags["destructive"]
		if !exists {
			*diags = append(*diags, diagnostic{pos: location, msg: "写工具必须显式声明 @mcp:destructive true 或 false"})
		} else {
			switch strings.TrimSpace(raw) {
			case "true":
				destructive = true
			case "false":
				destructive = false
			default:
				*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("@mcp:destructive 只能为 true 或 false，当前为 %q", raw)})
			}
		}
	default:
		*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("@mcp:access 必须为 read 或 write，当前为 %q", access)})
	}
	schema := strings.TrimSpace(tags["schema"])
	if schema == "" {
		*diags = append(*diags, diagnostic{pos: location, msg: "缺少 @mcp:schema"})
	} else if !validIdentifier(schema) {
		*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("@mcp:schema %q 不是合法标识符", schema)})
	} else if _, exists := vars[schema]; !exists {
		*diags = append(*diags, diagnostic{pos: location, msg: fmt.Sprintf("@mcp:schema 引用的包级变量 %s 不存在", schema)})
	}
	if len(*diags) > before {
		return toolRecord{}, false
	}
	return toolRecord{
		Method:      method,
		Name:        name,
		Description: description,
		Domain:      domain,
		ReadOnly:    readOnly,
		Destructive: destructive,
		Schema:      schema,
		Pos:         location,
	}, true
}

// validateSignature 校验工具方法签名必须为 (context.Context, json.RawMessage) (any, error)。
// 使用：buildRecord；边界：仅识别标准导入名称与 any/error 内建类型。
func validateSignature(fn *ast.FuncDecl, imports map[string]string) string {
	params := flattenFieldTypes(fn.Type.Params)
	results := flattenFieldTypes(fn.Type.Results)
	if len(params) != 2 {
		return fmt.Sprintf("工具方法 %s 必须有两个参数 (context.Context, json.RawMessage)，当前为 %d 个", fn.Name.Name, len(params))
	}
	if !isSelectorType(params[0], imports["context"], "Context") {
		return fmt.Sprintf("工具方法 %s 第一个参数必须为 context.Context", fn.Name.Name)
	}
	if !isSelectorType(params[1], imports["encoding/json"], "RawMessage") {
		return fmt.Sprintf("工具方法 %s 第二个参数必须为 json.RawMessage", fn.Name.Name)
	}
	if len(results) != 2 {
		return fmt.Sprintf("工具方法 %s 必须返回 (any, error)，当前为 %d 个返回值", fn.Name.Name, len(results))
	}
	if !isIdentType(results[0], "any") || !isIdentType(results[1], "error") {
		return fmt.Sprintf("工具方法 %s 返回值必须为 (any, error)", fn.Name.Name)
	}
	return ""
}

// flattenFieldTypes 展开参数/返回值类型列表。
// 使用：validateSignature；边界：多名称共享类型时按名称数量重复计数。
func flattenFieldTypes(fields *ast.FieldList) []ast.Expr {
	if fields == nil {
		return nil
	}
	var types []ast.Expr
	for _, field := range fields.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		for index := 0; index < count; index++ {
			types = append(types, field.Type)
		}
	}
	return types
}

// isSelectorType 判断表达式是否为指定导入本地名的 pkg.Type。
// 使用：validateSignature；边界：本地名为空时返回 false。
func isSelectorType(expr ast.Expr, localName, typeName string) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || localName == "" {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	return ok && ident.Name == localName && selector.Sel.Name == typeName
}

// isIdentType 判断表达式是否为指定内置标识符。
// 使用：validateSignature；边界：不解析类型别名。
func isIdentType(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}

// validToolName 判断工具名是否符合 snake_case 约束。
// 使用：buildRecord；边界：仅允许小写字母开头及小写字母、数字、下划线。
func validToolName(name string) bool {
	if name == "" {
		return false
	}
	for index, char := range name {
		if char >= 'a' && char <= 'z' {
			continue
		}
		if index > 0 && (char == '_' || (char >= '0' && char <= '9')) {
			continue
		}
		return false
	}
	return true
}

// validIdentifier 判断是否为合法 Go 标识符。
// 使用：校验 @mcp:schema；边界：不检查关键字。
func validIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for index, char := range value {
		if char == '_' || (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') {
			continue
		}
		if index > 0 && char >= '0' && char <= '9' {
			continue
		}
		return false
	}
	return true
}
