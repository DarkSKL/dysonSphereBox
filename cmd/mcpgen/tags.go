package main

// 文件职责：解析单个工具的属性和校验约束。使用：收集业务契约时调用。边界：不注册游戏桥能力。

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
)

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
	case "mod", "blueprint", "multiplayer", "community", "seed", "encyclopedia", "system":
	default:
		diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:group 必须为 mod/blueprint/multiplayer/community/seed/encyclopedia/system，当前为 %q", group)})
	}
	if name == "load_tools" {
		diags = append(diags, diagnostic{pos: location, msg: "load_tools 是会话保留工具名"})
	}
	domain := strings.TrimSpace(single["domain"])
	switch domain {
	case "read", "community", "mod", "blueprint", "multiplayer":
	default:
		diags = append(diags, diagnostic{pos: location, msg: fmt.Sprintf("@MCP:domain 必须为 read/community/mod/blueprint/multiplayer，当前为 %q", domain)})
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
