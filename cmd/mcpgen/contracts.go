package main

// 文件职责：提取业务注释并检查跨工具依赖。使用：按名称排序生成记录。边界：不绑定运行期服务。

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"
)

// collectContracts 职责：遍历业务包中的所有函数并解析 @MCP 工具契约。
// 使用：run；边界：未标注 @MCP 的函数忽略；存在标签但缺少 @MCP:tool 视为错误。
func collectContracts(packages []*scannedPackage) ([]toolRecord, diagnosticList) {
	var diags diagnosticList
	var records []toolRecord
	namePositions := make(map[string]token.Position)
	for _, pkg := range packages {
		for _, parsed := range pkg.files {
			for _, decl := range parsed.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				location := pkg.fset.Position(fn.Pos())
				tags, hasAny := rawMCPTags(fn.Doc)
				if !hasAny {
					continue
				}
				record, recordDiags := buildRecord(fn, tags, location)
				diags = append(diags, recordDiags...)
				if len(recordDiags) > 0 {
					continue
				}
				record.ContractImportPath = pkg.importPath
				if parsed.Name != nil {
					record.ContractPackage = parsed.Name.Name
				}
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

// rawMCPTags 从注释组中提取 @MCP 标签。
// 职责：解析单行或单行块注释中的 @MCP 标签文本。
// 使用：collectContracts 解析业务函数契约。
// 边界：非 @MCP 注释忽略，前缀大小写兼容；标签重复与空键交由 buildRecord 校验。
func rawMCPTags(doc *ast.CommentGroup) ([]mcpTag, bool) {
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
		tags = append(tags, tag)
	}
	return tags, len(tags) > 0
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
