package main

// 文件职责：扫描业务包与 Agent 包，解析业务函数上的 @MCP 注释并组装工具契约。
// 使用：run 调用 scanPackage、collectContracts 与 collectHandlers；边界：只做 AST 解析、契约校验与 Schema 生成，不写文件。

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// options 职责：保存生成器运行参数。
// 使用：main 与测试构造；边界：不包含运行期状态。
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

// parsedFile 职责：保存单个源文件的 AST 与文件名。
// 使用：collectContracts、collectHandlers；边界：只保存普通 Go 文件，跳过测试与生成文件。
type parsedFile struct {
	name string
	file *ast.File
}

// scannedPackage 职责：保存一个包的扫描结果与位置映射。
// 使用：run 传给契约或 Handler 收集逻辑；边界：fset 仅用于 AST 位置转换与诊断输出。
type scannedPackage struct {
	dir        string
	importPath string
	fset       *token.FileSet
	files      []*parsedFile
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
	Pos          token.Position
	// ContractDir/ContractPackage/ContractImportPath/ContractReceiver/ContractMethod 记录契约来源。
	ContractDir        string
	ContractPackage    string
	ContractImportPath string
	ContractReceiver   string
	ContractMethod     string
	// Direct/DirectServiceType/DirectServiceField/DirectStyle/DirectCallable 描述由生成器生成的业务直调闭包。
	Direct             bool
	DirectServiceType  string
	DirectServiceField string
	DirectStyle        string
	DirectCallable     string
}

// mcpTag 职责：描述一条解析后的 @MCP 注释标签。
// 使用：parseMCPTags 与契约校验；边界：pos 指向对应注释行。
type mcpTag struct {
	key   string
	value string
	pos   token.Position
}

// handlerInfo 职责：描述一个候选 AgentService 手写 Handler 方法。
// 使用：collectHandlers 与契约绑定校验；边界：只保存签名校验所需信息。
type handlerInfo struct {
	name       string
	pos        token.Position
	validSig   bool
	sigMessage string
}

// run 职责：执行完整生成流程：扫描、校验、渲染与原子写盘。
// 使用：main 与测试；边界：任一诊断或渲染/写盘失败都返回错误，且不覆盖旧输出。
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
	agentPackage, diags := scanPackage(opts.dir, opts.pkg, true)
	if len(diags) > 0 {
		return diags
	}
	if moduleRoot != "" {
		agentPackage.importPath = resolveImportPath(moduleRoot, modulePath, opts.dir)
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

	handlers, handlerDiags := collectHandlers(agentPackage)
	diags = append(diags, handlerDiags...)
	dependencies := collectDependencies(agentPackage)
	records, contractDiags := collectContracts(contracts)
	diags = append(diags, contractDiags...)
	diags = append(diags, validateDependencies(records)...)
	diags = append(diags, bindHandlers(records, handlers, dependencies, agentPackage)...)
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
// 使用：run 写盘前调用；边界：绝对路径直接使用，否则相对 Agent 扫描目录。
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
// 使用：run 分别扫描 Agent 包与业务契约包；边界：跳过 _test.go、*.gen.go、隐藏文件及构建约束不匹配的文件；requirePackage 非空时校验包名。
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
		result.files = append(result.files, &parsedFile{name: name, file: file})
	}
	if len(result.files) == 0 && len(diags) == 0 {
		diags = append(diags, diagnostic{msg: fmt.Sprintf("目录 %s 中没有成功解析的 Go 文件", dir)})
	}
	return result, diags
}

// collectHandlers 收集 Agent 包中的候选 Handler 并禁止 Agent 层出现工具契约标签。
// 职责：校验 Agent 层不承载任何 @MCP 注释，同时收集 *AgentService 的未导出 tool* 方法及其签名状态。
// 使用：run 在契约绑定与渲染前调用。
// 边界：仅接受 *AgentService 上的未导出方法作为 Handler；方法体与业务调用不在生成器职责内。
func collectHandlers(pkg *scannedPackage) (map[string]handlerInfo, diagnosticList) {
	var diags diagnosticList
	handlers := make(map[string]handlerInfo)
	for _, parsed := range pkg.files {
		for _, commentGroup := range parsed.file.Comments {
			for _, comment := range commentGroup.List {
				if strings.Contains(strings.ToLower(comment.Text), "@mcp:") {
					diags = append(diags, diagnostic{
						pos: pkg.fset.Position(comment.Pos()),
						msg: "Agent 层禁止声明 @MCP 标签；工具契约必须写在业务函数注释中",
					})
				}
			}
		}
		imports := collectImports(parsed.file)
		for _, decl := range parsed.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			location := pkg.fset.Position(fn.Pos())
			if fn.Recv == nil || !isAgentServiceReceiver(fn) {
				continue
			}
			info := handlerInfo{name: fn.Name.Name, pos: location}
			if !ast.IsExported(fn.Name.Name) && strings.HasPrefix(fn.Name.Name, "tool") {
				if msg := validateHandlerSignature(fn, imports); msg != "" {
					info.sigMessage = msg
				} else {
					info.validSig = true
				}
				if _, exists := handlers[fn.Name.Name]; exists {
					diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("Handler 方法 %s 重复声明", fn.Name.Name)})
					continue
				}
				handlers[fn.Name.Name] = info
			} else if ast.IsExported(fn.Name.Name) && strings.HasPrefix(fn.Name.Name, "tool") {
				diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("工具方法 %s 必须未导出，避免扩大 Wails 绑定面", fn.Name.Name)})
			}
		}
	}
	return handlers, diags
}

// collectDependencies 职责：收集 AgentService.Dependencies 中业务服务类型到字段名的映射。
// 使用：run 在绑定直接调用契约前调用。
// 边界：只扫描命名为 Dependencies 的结构体；无法解析的字段类型忽略。
func collectDependencies(pkg *scannedPackage) map[string]string {
	dependencies := make(map[string]string)
	for _, parsed := range pkg.files {
		for _, decl := range parsed.file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				typeSpec, ok := spec.(*ast.TypeSpec)
				if !ok || typeSpec.Name.Name != "Dependencies" {
					continue
				}
				structType, ok := typeSpec.Type.(*ast.StructType)
				if !ok || structType.Fields == nil {
					continue
				}
				for _, field := range structType.Fields.List {
					if len(field.Names) == 0 {
						continue
					}
					key := resolveTypeKey(field.Type, parsed.file, pkg.importPath)
					if key != "" {
						dependencies[key] = field.Names[0].Name
					}
				}
			}
		}
	}
	return dependencies
}

// resolveTypeKey 职责：把类型表达式解析为“导入路径.类型名”。
// 使用：collectDependencies 与 resolveDirectTarget。
// 边界：仅支持标识符、指针与单层包选择器，不处理泛型或嵌入类型。
func resolveTypeKey(expr ast.Expr, file *ast.File, packageImportPath string) string {
	switch value := expr.(type) {
	case *ast.StarExpr:
		return resolveTypeKey(value.X, file, packageImportPath)
	case *ast.Ident:
		if packageImportPath == "" {
			return ""
		}
		return packageImportPath + "." + value.Name
	case *ast.SelectorExpr:
		ident, ok := value.X.(*ast.Ident)
		if !ok {
			return ""
		}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			local := path[strings.LastIndex(path, "/")+1:]
			if spec.Name != nil {
				local = spec.Name.Name
			}
			if local == ident.Name {
				return path + "." + value.Sel.Name
			}
		}
	}
	return ""
}

// resolveDirectTarget 职责：解析无 @MCP:handler 只读契约的直调目标。
// 使用：collectContracts 在只读契约缺少 @MCP:handler 时调用。
// 边界：仅支持零参数服务方法，或首参为业务服务指针且无其它参数的自由函数；返回值必须为 (结果, error)。
func resolveDirectTarget(fn *ast.FuncDecl, parsed *parsedFile, pkg *scannedPackage) (toolRecord, diagnosticList) {
	location := pkg.fset.Position(fn.Pos())
	fail := func(message string) (toolRecord, diagnosticList) {
		return toolRecord{}, diagnosticList{{pos: location, msg: message}}
	}
	if pkg.importPath == "" {
		return fail(fmt.Sprintf("直调契约 %s 需要可解析的 Go 模块导入路径", fn.Name.Name))
	}
	if !ast.IsExported(fn.Name.Name) {
		return fail(fmt.Sprintf("直调契约函数 %s 必须导出，供生成代码跨包调用", fn.Name.Name))
	}
	results := flattenFieldTypes(fn.Type.Results)
	if len(results) != 2 || !isIdentType(results[1], "error") {
		return fail(fmt.Sprintf("直调契约 %s 必须返回 (结果, error)", fn.Name.Name))
	}
	if fn.Recv != nil {
		if len(flattenFieldTypes(fn.Type.Params)) != 0 {
			return fail(fmt.Sprintf("直调契约方法 %s 暂不支持参数", fn.Name.Name))
		}
		if len(fn.Recv.List) != 1 {
			return fail(fmt.Sprintf("直调契约方法 %s 接收者无效", fn.Name.Name))
		}
		serviceType := resolveTypeKey(fn.Recv.List[0].Type, parsed.file, pkg.importPath)
		if serviceType == "" {
			return fail(fmt.Sprintf("直调契约方法 %s 无法解析接收者服务类型", fn.Name.Name))
		}
		return toolRecord{Direct: true, DirectServiceType: serviceType, DirectStyle: "method", DirectCallable: fn.Name.Name}, nil
	}
	params := flattenFieldTypes(fn.Type.Params)
	if len(params) != 1 {
		return fail(fmt.Sprintf("直调契约函数 %s 必须接收且仅接收一个业务服务指针参数", fn.Name.Name))
	}
	paramField := fn.Type.Params.List[0]
	if len(paramField.Names) == 0 {
		return fail(fmt.Sprintf("直调契约函数 %s 必须声明业务服务参数名", fn.Name.Name))
	}
	if _, ok := paramField.Type.(*ast.StarExpr); !ok {
		return fail(fmt.Sprintf("直调契约函数 %s 的业务服务参数必须为指针", fn.Name.Name))
	}
	serviceType := resolveTypeKey(paramField.Type, parsed.file, pkg.importPath)
	if serviceType == "" {
		return fail(fmt.Sprintf("直调契约函数 %s 无法解析业务服务参数类型", fn.Name.Name))
	}
	return toolRecord{Direct: true, DirectServiceType: serviceType, DirectStyle: "function", DirectCallable: fn.Name.Name}, nil
}

// isAgentServiceReceiver 职责：判断方法接收者是否为 *AgentService。
// 使用：collectHandlers 过滤目标方法；边界：仅接受指针接收者。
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

// collectImports 职责：收集文件的导入路径到本地名称映射。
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

// validateHandlerSignature 职责：校验 Handler 方法签名必须为 (context.Context, json.RawMessage) (any, error)。
// 使用：collectHandlers；边界：仅识别标准导入名称与 any/error 内建类型。
func validateHandlerSignature(fn *ast.FuncDecl, imports map[string]string) string {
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

// flattenFieldTypes 职责：展开参数/返回值类型列表。
// 使用：validateHandlerSignature；边界：多名称共享类型时按名称数量重复计数。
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

// isSelectorType 职责：判断表达式是否为指定导入本地名的 pkg.Type。
// 使用：validateHandlerSignature；边界：本地名为空时返回 false。
func isSelectorType(expr ast.Expr, localName, typeName string) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || localName == "" {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	return ok && ident.Name == localName && selector.Sel.Name == typeName
}

// isIdentType 职责：判断表达式是否为指定内置标识符。
// 使用：validateHandlerSignature；边界：不解析类型别名。
func isIdentType(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}

// collectContracts 职责：遍历业务包中的所有函数并解析 @MCP 工具契约。
// 使用：run；边界：未标注 @MCP 的函数忽略；存在标签但缺少 @MCP:tool 视为错误。
func collectContracts(packages []*scannedPackage) ([]toolRecord, diagnosticList) {
	var diags diagnosticList
	var records []toolRecord
	namePositions := make(map[string]token.Position)
	for _, pkg := range packages {
		for _, parsed := range pkg.files {
			for _, decl := range parsed.file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				location := pkg.fset.Position(fn.Pos())
				tags, hasAny := rawMCPTags(fn.Doc, pkg.fset)
				if !hasAny {
					continue
				}
				record, recordDiags := buildRecord(fn, tags, location)
				diags = append(diags, recordDiags...)
				if len(recordDiags) > 0 {
					continue
				}
				record.ContractDir = pkg.dir
				record.ContractImportPath = pkg.importPath
				if parsed.file.Name != nil {
					record.ContractPackage = parsed.file.Name.Name
				}
				record.ContractReceiver = receiverExpression(fn)
				record.ContractMethod = fn.Name.Name
				if record.Handler == "" {
					target, targetDiags := resolveDirectTarget(fn, parsed, pkg)
					diags = append(diags, targetDiags...)
					if len(targetDiags) > 0 {
						continue
					}
					record.Direct = target.Direct
					record.DirectServiceType = target.DirectServiceType
					record.DirectStyle = target.DirectStyle
					record.DirectCallable = target.DirectCallable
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
	}
	sort.Slice(records, func(left, right int) bool {
		return records[left].Name < records[right].Name
	})
	return records, diags
}

// receiverExpression 返回契约函数的接收者表达式文本。
// 职责：记录方法所属接收者类型，为后续生成直接调用适配器保留来源信息。
// 使用：collectContracts 填充 toolRecord。
// 边界：仅处理常见标识符与指针接收者，不解析泛型接收者参数。
func receiverExpression(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return ""
	}
	switch receiver := fn.Recv.List[0].Type.(type) {
	case *ast.Ident:
		return receiver.Name
	case *ast.StarExpr:
		if ident, ok := receiver.X.(*ast.Ident); ok {
			return "*" + ident.Name
		}
	}
	return ""
}

// rawMCPTags 从注释组中提取 @MCP 标签。
// 职责：解析单行或单行块注释中的 @MCP 标签文本与源码位置。
// 使用：collectHandlers 检查 Agent 层禁令，collectContracts 解析业务函数契约。
// 边界：非 @MCP 注释忽略，前缀大小写兼容；标签重复与空键交由 buildRecord 校验。
func rawMCPTags(doc *ast.CommentGroup, fset *token.FileSet) ([]mcpTag, bool) {
	if doc == nil {
		return nil, false
	}
	var tags []mcpTag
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
		if !strings.HasPrefix(strings.ToLower(text), "@mcp:") {
			continue
		}
		rest := strings.TrimSpace(text[len("@mcp:"):])
		key := rest
		value := ""
		if index := strings.IndexAny(rest, " \t"); index >= 0 {
			key = rest[:index]
			value = strings.TrimSpace(rest[index+1:])
		}
		tag := mcpTag{key: strings.TrimSpace(key), value: value}
		if fset != nil {
			tag.pos = fset.Position(comment.Pos())
		}
		tags = append(tags, tag)
	}
	return tags, len(tags) > 0
}

// buildRecord 职责：校验单个业务函数的契约声明并组装工具记录。
// 使用：collectContracts；边界：校验失败时返回诊断且不生成记录；Schema 完全来自业务注释中的 param/required/schema。
func buildRecord(fn *ast.FuncDecl, rawTags []mcpTag, location token.Position) (toolRecord, diagnosticList) {
	var diags diagnosticList
	single := make(map[string]string)
	params := make(map[string]string)
	var required []string
	var prompts []string
	var dependencies []string
	var schemaRaw string
	hasTool := false
	for _, tag := range rawTags {
		if tag.key == "" {
			diags = append(diags, diagnostic{pos: location, msg: "无效的 @MCP 标签（缺少键名）"})
			continue
		}
		switch tag.key {
		case "tool", "name", "displayName", "description", "group", "domain", "access", "destructive", "hidden", "handler":
			if _, exists := single[tag.key]; exists {
				diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("重复的 @MCP:%s 标签", tag.key)})
				continue
			}
			single[tag.key] = strings.TrimSpace(tag.value)
			if tag.key == "tool" {
				hasTool = true
			}
		case "prompt":
			line := strings.TrimSpace(tag.value)
			if line == "" {
				diags = append(diags, diagnostic{pos: location, msg: "@MCP:prompt 不能为空"})
				continue
			}
			if strings.ContainsAny(line, "\r\n") {
				diags = append(diags, diagnostic{pos: location, msg: "@MCP:prompt 每条标签必须为单行文本"})
				continue
			}
			prompts = append(prompts, line)
		case "depends":
			for _, item := range strings.Split(tag.value, ",") {
				name := strings.TrimSpace(item)
				if name == "" {
					continue
				}
				if !validToolName(name) {
					diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:depends 引用的工具名 %q 不合法", name)})
					continue
				}
				dependencies = append(dependencies, name)
			}
		case "param":
			name, fragment, ok := splitParamTag(tag.value)
			if !ok {
				diags = append(diags, diagnostic{pos: location, msg: "@MCP:param 格式必须为“参数名 JSON Schema”"})
				continue
			}
			if _, exists := params[name]; exists {
				diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("重复的 @MCP:param 参数 %q", name)})
				continue
			}
			compacted, err := compactJSON(fragment)
			if err != nil {
				diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:param %s 不是合法 JSON：%v", name, err)})
				continue
			}
			params[name] = compacted
		case "required":
			for _, item := range strings.Split(tag.value, ",") {
				name := strings.TrimSpace(item)
				if name == "" {
					continue
				}
				required = append(required, name)
			}
		case "schema":
			if strings.TrimSpace(tag.value) == "" {
				diags = append(diags, diagnostic{pos: location, msg: "@MCP:schema 缺少 Schema JSON"})
				continue
			}
			if schemaRaw != "" {
				diags = append(diags, diagnostic{pos: location, msg: "重复的 @MCP:schema 标签"})
				continue
			}
			compacted, err := compactJSON(tag.value)
			if err != nil {
				diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:schema 不是合法 JSON：%v", err)})
				continue
			}
			schemaRaw = compacted
		default:
			diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("未知的 @MCP 标签：@MCP:%s", tag.key)})
		}
	}
	if !hasTool {
		diags = append(diags, diagnostic{pos: location, msg: "存在 @MCP 标签但缺少 @MCP:tool"})
		return toolRecord{}, diags
	}
	name := strings.TrimSpace(single["name"])
	if name == "" {
		diags = append(diags, diagnostic{pos: location, msg: "缺少 @MCP:name"})
	} else if !validToolName(name) {
		diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("工具名 %q 必须为 snake_case（小写字母开头，仅含小写字母、数字与下划线）", name)})
	}
	displayName := strings.TrimSpace(single["displayName"])
	if displayName == "" {
		diags = append(diags, diagnostic{pos: location, msg: "缺少 @MCP:displayName"})
	}
	if strings.ContainsAny(displayName, "\r\n") {
		diags = append(diags, diagnostic{pos: location, msg: "@MCP:displayName 必须为单行文本"})
	}
	description := strings.TrimSpace(single["description"])
	if description == "" {
		diags = append(diags, diagnostic{pos: location, msg: "缺少 @MCP:description"})
	}
	if strings.ContainsAny(description, "\r\n") {
		diags = append(diags, diagnostic{pos: location, msg: "@MCP:description 必须为单行文本"})
	}
	if len(prompts) == 0 {
		diags = append(diags, diagnostic{pos: location, msg: "缺少 @MCP:prompt（每个工具必须维护独立提示词）"})
	}
	hidden := false
	if raw, exists := single["hidden"]; exists {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true":
			hidden = true
		case "false":
			hidden = false
		default:
			diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:hidden 只能为 true 或 false，当前为 %q", raw)})
		}
	}
	seenDependency := make(map[string]bool)
	uniqueDependencies := make([]string, 0, len(dependencies))
	for _, item := range dependencies {
		if seenDependency[item] {
			diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:depends 引用的工具 %q 重复", item)})
			continue
		}
		seenDependency[item] = true
		uniqueDependencies = append(uniqueDependencies, item)
	}
	group := strings.TrimSpace(single["group"])
	switch group {
	case "mod", "blueprint", "multiplayer", "community", "seed", "encyclopedia", "system", "game":
	default:
		diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:group 必须为 mod/blueprint/multiplayer/community/seed/encyclopedia/system/game，当前为 %q", group)})
	}
	if name == "load_tools" {
		diags = append(diags, diagnostic{pos: location, msg: "load_tools 是会话保留工具名"})
	}
	domain := strings.TrimSpace(single["domain"])
	switch domain {
	case "read", "community", "mod", "blueprint", "multiplayer", "game":
	default:
		diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:domain 必须为 read/community/mod/blueprint/multiplayer/game，当前为 %q", domain)})
	}
	access := strings.TrimSpace(single["access"])
	readOnly := false
	destructive := false
	switch access {
	case "read":
		readOnly = true
		if domain != "" && domain != "read" && domain != "community" {
			diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:access read 要求 @MCP:domain 为 read 或 community，当前为 %q", domain)})
		}
		if raw, exists := single["destructive"]; exists && strings.TrimSpace(raw) != "false" {
			diags = append(diags, diagnostic{pos: location, msg: "只读工具的 @MCP:destructive 只能为 false 或省略"})
		}
	case "write":
		if domain == "read" {
			diags = append(diags, diagnostic{pos: location, msg: "@MCP:access write 不能使用 @MCP:domain read"})
		}
		raw, exists := single["destructive"]
		if !exists {
			diags = append(diags, diagnostic{pos: location, msg: "写工具必须显式声明 @MCP:destructive true 或 false"})
		} else {
			switch strings.TrimSpace(raw) {
			case "true":
				destructive = true
			case "false":
				destructive = false
			default:
				diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:destructive 只能为 true 或 false，当前为 %q", raw)})
			}
		}
	default:
		diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:access 必须为 read 或 write，当前为 %q", access)})
	}
	handler := strings.TrimSpace(single["handler"])
	if handler == "" {
		if !readOnly {
			diags = append(diags, diagnostic{pos: location, msg: "缺少 @MCP:handler（写工具必须绑定手写 Handler）"})
		} else if len(params) > 0 || len(required) > 0 || schemaRaw != "" {
			diags = append(diags, diagnostic{pos: location, msg: "无 @MCP:handler 的只读直调工具暂不支持输入参数，请保留手写 Handler"})
		}
	} else if !validIdentifier(handler) {
		diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:handler %q 不是合法标识符", handler)})
	}
	if schemaRaw != "" && (len(params) > 0 || len(required) > 0) {
		diags = append(diags, diagnostic{pos: location, msg: "@MCP:schema 不能与 @MCP:param 或 @MCP:required 同时使用"})
	}
	seenRequired := make(map[string]bool)
	for _, item := range required {
		if schemaRaw != "" {
			diags = append(diags, diagnostic{pos: location, msg: "@MCP:required 不能与 @MCP:schema 同时使用"})
			break
		}
		if seenRequired[item] {
			diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:required 参数 %q 重复", item)})
			continue
		}
		seenRequired[item] = true
		if _, exists := params[item]; !exists {
			diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:required 引用了未声明的参数 %q", item)})
		}
	}
	if len(diags) > 0 {
		return toolRecord{}, diags
	}
	schema, err := buildSchema(params, required, schemaRaw)
	if err != nil {
		return toolRecord{}, diagnosticList{{pos: location, msg: fmt.Sprintf("生成输入 Schema 失败：%v", err)}}
	}
	return toolRecord{
		Name:         name,
		DisplayName:  displayName,
		Description:  description,
		Group:        group,
		Domain:       domain,
		Prompt:       strings.Join(prompts, "\n"),
		Dependencies: uniqueDependencies,
		Hidden:       hidden,
		ReadOnly:     readOnly,
		Destructive:  destructive,
		Schema:       schema,
		Handler:      handler,
		Pos:          location,
	}, diags
}

// validateDependencies 校验工具依赖声明必须指向已存在且未隐藏的其他工具。
// 职责：阻止依赖自引用、未知工具或隐藏工具造成提示词与能力边界泄露。
// 使用：run 在收集全部契约后调用；边界：只校验声明关系，不推导运行期调用顺序。
func validateDependencies(records []toolRecord) diagnosticList {
	var diags diagnosticList
	byName := make(map[string]toolRecord, len(records))
	for _, record := range records {
		byName[record.Name] = record
	}
	for _, record := range records {
		for _, dependency := range record.Dependencies {
			if dependency == record.Name {
				diags = append(diags, diagnostic{pos: record.Pos, msg: fmt.Sprintf("工具 %s 不能依赖自身", record.Name)})
				continue
			}
			target, exists := byName[dependency]
			if !exists {
				diags = append(diags, diagnostic{pos: record.Pos, msg: fmt.Sprintf("@MCP:depends 引用了不存在的工具 %q", dependency)})
				continue
			}
			if target.Hidden {
				diags = append(diags, diagnostic{pos: record.Pos, msg: fmt.Sprintf("工具 %s 不能声明依赖隐藏工具 %q", record.Name, dependency)})
			}
		}
	}
	return diags
}

// splitParamTag 职责：拆分 @MCP:param 的参数名与 JSON 片段。
// 使用：buildRecord；边界：参数名与 JSON 之间至少需要一个空白，JSON 可包含空白。
func splitParamTag(value string) (string, string, bool) {
	trimmed := strings.TrimSpace(value)
	index := strings.IndexAny(trimmed, " \t")
	if index <= 0 {
		return "", "", false
	}
	name := strings.TrimSpace(trimmed[:index])
	fragment := strings.TrimSpace(trimmed[index+1:])
	if !validIdentifier(name) || fragment == "" {
		return "", "", false
	}
	return name, fragment, true
}

// compactJSON 校验并规范化 JSON 文本。
// 职责：保证标签中的 JSON 合法，并通过编码器排序对象键、去除多余空白。
// 使用：buildRecord 处理 @MCP:param 与 @MCP:schema。
// 边界：不改变 JSON 语义，保留数字原始精度，不接受追加的第二个 JSON 值。
func compactJSON(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("JSON 为空")
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return "", fmt.Errorf("JSON 只能包含单个值")
		}
		return "", err
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(normalized), nil
}

// buildSchema 职责：根据注释拼接最终输入 JSON Schema。
// 使用：buildRecord；边界：无参数时生成空对象并固定 additionalProperties=false；整体 schema 原样保留其约束。
func buildSchema(params map[string]string, required []string, schemaRaw string) (string, error) {
	if schemaRaw != "" {
		return schemaRaw, nil
	}
	properties := make(map[string]json.RawMessage, len(params))
	for name, raw := range params {
		properties[name] = json.RawMessage(raw)
	}
	object := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		object["required"] = required
	}
	raw, err := json.Marshal(object)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// bindHandlers 职责：校验契约与手写 Handler 的绑定，以及只读直调契约的依赖字段。
// 使用：run；边界：有 handler 的契约必须绑定签名合法且未被重复绑定的 Handler，无 handler 的只读契约必须能映射到 Dependencies 字段，每个 tool* 方法必须恰好被一个契约引用。
func bindHandlers(records []toolRecord, handlers map[string]handlerInfo, dependencies map[string]string, pkg *scannedPackage) diagnosticList {
	var diags diagnosticList
	used := make(map[string]token.Position)
	recordByHandler := make(map[string]token.Position)
	for index := range records {
		record := &records[index]
		if record.Handler == "" {
			if !record.Direct || record.DirectServiceType == "" {
				diags = append(diags, diagnostic{pos: record.Pos, msg: fmt.Sprintf("工具 %s 缺少可用的直调业务目标", record.Name)})
				continue
			}
			field, exists := dependencies[record.DirectServiceType]
			if !exists {
				diags = append(diags, diagnostic{pos: record.Pos, msg: fmt.Sprintf("直调契约 %s 引用的服务类型 %s 未注入 AgentService.Dependencies", record.Name, record.DirectServiceType)})
				continue
			}
			record.DirectServiceField = field
			continue
		}
		info, exists := handlers[record.Handler]
		if !exists {
			diags = append(diags, diagnostic{pos: record.Pos, msg: fmt.Sprintf("@MCP:handler 引用的 AgentService 方法 %s 不存在或不是 tool* 方法", record.Handler)})
			continue
		}
		if !info.validSig {
			diags = append(diags, diagnostic{pos: info.pos, msg: info.sigMessage})
			continue
		}
		if previous, exists := used[record.Handler]; exists {
			diags = append(diags, diagnostic{pos: record.Pos, msg: fmt.Sprintf("@MCP:handler %s 已被 %s:%d 的工具契约绑定", record.Handler, previous.Filename, previous.Line)})
			continue
		}
		used[record.Handler] = record.Pos
		recordByHandler[record.Handler] = record.Pos
	}
	for _, parsed := range pkg.files {
		for _, decl := range parsed.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !isAgentServiceReceiver(fn) {
				continue
			}
			if !strings.HasPrefix(fn.Name.Name, "tool") || ast.IsExported(fn.Name.Name) {
				continue
			}
			if _, exists := recordByHandler[fn.Name.Name]; exists {
				continue
			}
			diags = append(diags, diagnostic{
				pos: pkg.fset.Position(fn.Pos()),
				msg: fmt.Sprintf("Handler 方法 %s 未被任何业务函数上的 @MCP:handler 绑定", fn.Name.Name),
			})
		}
	}
	return diags
}

// validToolName 职责：判断工具名是否符合 snake_case 约束。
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

// validIdentifier 职责：判断是否为合法 Go 标识符。
// 使用：校验 @MCP:handler 与 @MCP:param；边界：不检查关键字。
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
