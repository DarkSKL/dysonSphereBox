package main

// 文件职责：解析业务依赖和可直调的只读目标。使用：扫描器复用 AST 类型检查。边界：有业务参数的工具必须绑定适配器。

import (
	"fmt"
	"go/ast"
	"strconv"
	"strings"
)

// collectDependencies 职责：收集 注册表 Dependencies 中业务服务类型到字段名的映射。
// 使用：run 在绑定直接调用契约前调用。
// 边界：只扫描命名为 Dependencies 的结构体；无法解析的字段类型忽略。
func collectDependencies(pkg *scannedPackage) map[string]string {
	dependencies := make(map[string]string)
	for _, parsed := range pkg.files {
		for _, decl := range parsed.Decls {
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
					key := resolveTypeKey(field.Type, parsed, pkg.importPath)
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
func resolveDirectTarget(fn *ast.FuncDecl, parsed *ast.File, pkg *scannedPackage) (toolRecord, diagnosticList) {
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
		serviceType := resolveTypeKey(fn.Recv.List[0].Type, parsed, pkg.importPath)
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
	serviceType := resolveTypeKey(paramField.Type, parsed, pkg.importPath)
	if serviceType == "" {
		return fail(fmt.Sprintf("直调契约函数 %s 无法解析业务服务参数类型", fn.Name.Name))
	}
	return toolRecord{Direct: true, DirectServiceType: serviceType, DirectStyle: "function", DirectCallable: fn.Name.Name}, nil
}

// collectImports 职责：收集文件的导入路径到本地名称映射。
// 使用：签名校验识别 工具适配器返回类型；边界：忽略空导入与点导入。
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
