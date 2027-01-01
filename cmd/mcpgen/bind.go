package main

// 文件职责：校验领域适配器并绑定工具声明。使用：生成前静态扫描。边界：不加载业务包或创建服务实例。

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// handlerInfo 职责：保存已验证的工厂方法。使用：从业务声明绑定至注册表字段。边界：不执行方法。
type handlerInfo struct {
	pos  token.Position
	call string
}

// collectHandlers 职责：扫描注册表和每个一级领域包。使用：在业务契约解析前建立唯一索引。边界：仅业务服务允许声明工具契约，仅扫描业务生产源码。
func collectHandlers(root *scannedPackage) (map[string]handlerInfo, diagnosticList) {
	handlers := make(map[string]handlerInfo)
	diags := scanAdapters(root, "", handlers)
	entries, err := os.ReadDir(root.dir)
	if err != nil {
		return nil, append(diags, diagnostic{msg: err.Error()})
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" {
			continue
		}
		child, problems := scanPackage(filepath.Join(root.dir, name), name, true)
		diags = append(diags, problems...)
		if child != nil {
			diags = append(diags, scanAdapters(child, name, handlers)...)
		}
	}
	return handlers, diags
}

// scanAdapters 职责：把 ToolX 工厂对应到既有 toolX 注释。使用：逐文件核对真实导入别名。边界：跨域重名及错误接收者不能覆盖已有绑定。
func scanAdapters(pkg *scannedPackage, domain string, handlers map[string]handlerInfo) diagnosticList {
	var diags diagnosticList
	for _, p := range pkg.files {
		for _, group := range p.Comments {
			for _, c := range group.List {
				if strings.Contains(strings.ToLower(c.Text), "@mcp:") {
					diags = append(diags, diagnostic{pos: pkg.fset.Position(c.Pos()), msg: "Agent 层禁止声明 @MCP 标签，工具契约必须写在业务函数注释中"})
				}
			}
		}
		alias := collectImports(p)["DysonSphereBox/agent/toolkit"]
		for _, decl := range p.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(fn.Name.Name, "Tool") {
				continue
			}
			name := fn.Name.Name
			loc := pkg.fset.Position(fn.Pos())
			receiver := flattenFieldTypes(fn.Recv)
			if domain == "" || len(name) <= 4 || len(receiver) != 1 {
				diags = append(diags, diagnostic{pos: loc, msg: "适配器 " + name + " 必须是领域 Tools 的导出方法"})
				continue
			}
			typ := receiver[0]
			if ptr, ok := typ.(*ast.StarExpr); ok {
				typ = ptr.X
			}
			results := flattenFieldTypes(fn.Type.Results)
			if !isIdentType(typ, "Tools") || len(flattenFieldTypes(fn.Type.Params)) != 0 || len(results) != 1 || !isSelectorType(results[0], alias, "Handler") {
				diags = append(diags, diagnostic{pos: loc, msg: "适配器 " + name + " 签名必须为 (Tools) " + name + "() toolkit.Handler"})
				continue
			}
			key := "t" + name[1:]
			if prev, exists := handlers[key]; exists {
				diags = append(diags, diagnostic{pos: loc, msg: fmt.Sprintf("Handler 方法 %s 重复声明，首次为 %s:%d", name, prev.pos.Filename, prev.pos.Line)})
				continue
			}
			handlers[key] = handlerInfo{pos: loc, call: "s." + domain + "." + name + "()"}
		}
	}
	return diags
}

// bindHandlers 职责：核对业务注释与适配器的一一映射。使用：渲染前确定唯一调用目标。边界：缺失、复用、孤儿和未注入的直调依赖一律拒绝。
func bindHandlers(records []toolRecord, handlers map[string]handlerInfo, dependencies map[string]string) diagnosticList {
	var diags diagnosticList
	used := make(map[string]token.Position)
	for i := range records {
		r := &records[i]
		if r.Direct {
			field, ok := dependencies[r.DirectServiceType]
			if !ok {
				diags = append(diags, diagnostic{pos: r.Pos, msg: fmt.Sprintf("直调契约 %s 引用的服务类型 %s 未注入 Dependencies", r.Name, r.DirectServiceType)})
			}
			r.DirectServiceField = field
			continue
		}
		h, exists := handlers[r.Handler]
		if !exists {
			diags = append(diags, diagnostic{pos: r.Pos, msg: fmt.Sprintf("@MCP:handler 对应的适配器 %s 不存在", r.Handler)})
			continue
		}
		if prev, exists := used[r.Handler]; exists {
			diags = append(diags, diagnostic{pos: r.Pos, msg: fmt.Sprintf("@MCP:handler %s 已被 %s:%d 的工具契约绑定", r.Handler, prev.Filename, prev.Line)})
			continue
		}
		used[r.Handler] = r.Pos
		r.Adapter = h.call
	}
	var orphans []string
	for name := range handlers {
		if _, ok := used[name]; !ok {
			orphans = append(orphans, name)
		}
	}
	sort.Strings(orphans)
	for _, name := range orphans {
		diags = append(diags, diagnostic{pos: handlers[name].pos, msg: "Handler 方法 " + name + " 未被任何业务函数上的 @MCP:handler 绑定"})
	}
	return diags
}
