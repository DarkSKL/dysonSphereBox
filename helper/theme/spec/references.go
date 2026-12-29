package spec

// 文件职责：验证页面、导航与业务实例的关系。使用：通过 Schema 校验后。边界：组件与动作来自发布包的封闭清单。

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
)

// modules 职责：载入官方模块及其可拆控件；使用：验证部件与实例；边界：目录不接受主题覆盖。
var modules = sync.OnceValue(func() map[string]map[string]bool {
	var catalog []struct {
		ID    string `json:"id"`
		Parts []struct {
			Key string `json:"key"`
		} `json:"parts"`
	}
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		panic(err)
	}
	result := map[string]map[string]bool{}
	for _, module := range catalog {
		keys := map[string]bool{}
		for _, part := range module.Parts {
			keys[part.Key] = true
		}
		result[module.ID] = keys
	}
	return result
})

// listsJSON 职责：内置列表和可改部件清单；使用：与设计器共用；边界：文件只能指定清单中的键名。
//
//go:embed lists.json
var listsJSON []byte

// itemCatalog 职责：按控件类型索引条目模板；使用：配置预览和存档校验；边界：不接受来自主题的选择器。
var itemCatalog = sync.OnceValue(func() map[string]map[string]bool {
	var lists []struct {
		Types []string
		Grid  string
		Parts map[string]json.RawMessage
	}
	if err := json.Unmarshal(listsJSON, &lists); err != nil {
		panic(err)
	}
	result := map[string]map[string]bool{}
	for _, list := range lists {
		keys := map[string]bool{"$grid": list.Grid != ""}
		for part := range list.Parts {
			keys[part] = true
		}
		for _, kind := range list.Types {
			result[kind] = keys
		}
	}
	return result
})

// checkItems 职责：按控件校验列表部件；使用：与图层一起校验；边界：不允许重绑条目点击事件。
func checkItems(kind, at string, config map[string]any) error {
	allowed := itemCatalog()[kind]
	if allowed == nil {
		return fmt.Errorf("%s.items 控件 %s 不支持条目模板", at, kind)
	}
	if !allowed["$grid"] && (config["minWidth"] != nil || config["gap"] != nil) {
		return fmt.Errorf("%s.items 仅网格列表支持 minWidth 和 gap", at)
	}
	parts, _ := config["parts"].(map[string]any)
	for key := range parts {
		if !allowed[key] {
			return fmt.Errorf("%s.items.parts.%s 不属于控件 %s", at, key, kind)
		}
	}
	return nil
}

// field 职责：读取可选文本字段；使用：已校验对象；边界：缺省返回空串。
func field(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// checkTitleBar 职责：保证顶部栏有可用的主题库入口；使用：结构校验前提示如何修复；边界：未声明顶部栏的原有配置使用内置入口。
func checkTitleBar(d Document) error {
	raw, custom := d["titleBar"]
	if !custom {
		return nil
	}
	bar, _ := raw.(map[string]any)
	seen := make(map[string]bool)
	visible := false
	for _, rawItem := range sequence(bar["items"]) {
		item, _ := rawItem.(map[string]any)
		kind := field(item, "type")
		if kind == "" {
			continue
		}
		if seen[kind] {
			return fmt.Errorf("顶部栏的 %s 重复了，每种控件只能保留一个", kind)
		}
		seen[kind] = true
		if kind == "themes" {
			hidden, _ := item["hidden"].(bool)
			visible = !hidden
		}
	}
	if !visible {
		return fmt.Errorf("顶部栏必须保留可见的「我的主题」。请在 titleBar.items 中添加 {\"type\":\"themes\"} 或取消隐藏")
	}
	return nil
}

// checkDocument 职责：限制配置引用与复杂度；使用：正式与预览共用；边界：重复同类控件不能共用状态。
func checkDocument(d Document) error {
	ids := map[string]bool{}
	pages := map[string]bool{}
	for _, item := range sequence(d["pages"]) {
		p := item.(map[string]any)
		id := field(p, "id")
		if strings.TrimSpace(field(p, "title")) == "" {
			return fmt.Errorf("页面 %s 缺少标题", id)
		}
		pages[id] = true
	}
	if home := field(d, "home"); home != "" && !pages[home] {
		return fmt.Errorf("home 指向不存在的页面 %s", home)
	}
	instances, _ := d["instances"].(map[string]any)
	for k, v := range instances {
		if modules()[v.(string)] == nil {
			return fmt.Errorf("instances.%s 指向未知功能 %s", k, v)
		}
		if k == "__proto__" || k == "prototype" || k == "constructor" {
			return fmt.Errorf("instances.%s 是保留名称", k)
		}
	}
	links := map[string]bool{}
	activities := map[string]string{}
	independent := 0
	var visit func([]any, string, string, int) error
	visit = func(list []any, where, kind string, depth int) error {
		if depth > 14 {
			return fmt.Errorf("%s 嵌套超过 14 层", where)
		}
		for i, e := range list {
			n := e.(map[string]any)
			id := field(n, "id")
			at := fmt.Sprintf("%s[%d]（%s）", where, i, id)
			if ids[id] || id == "__proto__" || id == "constructor" || id == "prototype" {
				return fmt.Errorf("%s 的 id 重复或使用了保留名称", at)
			}
			ids[id] = true
			if len(ids) > 1600 {
				return fmt.Errorf("%s 超出单套主题 1600 个元素的上限", at)
			}
			targets := 0
			if page := field(n, "page"); page != "" {
				targets++
				if !pages[page] {
					return fmt.Errorf("%s.page 找不到目标页面 %s", at, page)
				}
			}
			if field(n, "slug") != "" && field(n, "route") != "community.activity" {
				return fmt.Errorf("%s.slug 只能用于跳转到 community.activity", at)
			}
			if route := field(n, "route"); route != "" {
				targets++
				if modules()[route] == nil {
					return fmt.Errorf("%s.route 不支持官方入口 %s", at, route)
				}
			}
			if field(n, "action") != "" {
				targets++
			}
			children := sequence(n["children"])
			if targets > 1 || kind == "entry" && ((len(children) == 0 && targets == 0) || (len(children) > 0 && targets != 0)) {
				return fmt.Errorf("%s 请选择一个跳转目标、预设动作或子菜单", at)
			}
			if kind == "node" {
				t, group := field(n, "type"), field(n, "instance")
				props, _ := n["props"].(map[string]any)
				for _, key := range []string{"hideBrand", "hideProgress", "sceneOpacity", "textPosition", "titleSize"} {
					if _, ok := props[key]; ok && t != "game.home.results" {
						return fmt.Errorf("%s.props.%s 仅用于游戏首页内容 game.home.results", at, key)
					}
				}
				if slug := field(props, "slug"); slug != "" {
					if !strings.HasPrefix(t, "community.activity.") {
						return fmt.Errorf("%s.props.slug 只能用于活动控件", at)
					}
					if group != "" {
						if previous := activities[group]; previous != "" && previous != slug {
							return fmt.Errorf("%s.props.slug 与同一实例的 %s 不一致，请为不同活动分配独立实例", at, previous)
						}
						activities[group] = slug
					}
				}
				if items, ok := n["items"].(map[string]any); ok {
					if err := checkItems(t, at, items); err != nil {
						return err
					}
				}
				switch t {
				case "text", "image", "icon", "button", "rectangle", "circle", "line", "divider", "gradient", "container", "group", "row", "column", "grid":
					if group != "" {
						return fmt.Errorf("%s 基础控件不能指定业务实例", at)
					}
					if t == "image" {
						if field(props, "source") == "" {
							return fmt.Errorf("%s.props.source 需要指定图片", at)
						}
					}
				default:
					idx := strings.LastIndex(t, ".")
					if idx < 1 || !modules()[t[:idx]][t[idx+1:]] {
						return fmt.Errorf("%s.type 未知控件 %s，详见主题编写手册", at, t)
					}
					if targets > 0 {
						return fmt.Errorf("%s 业务控件不能替换原有动作", at)
					}
					if group == "" {
						independent++
						if independent+len(instances) > 180 {
							return fmt.Errorf("%s 业务实例超过 180 份，未指定 instance 的控件分别计数", at)
						}
					}
					if group != "" {
						if field(instances, group) != t[:idx] {
							return fmt.Errorf("%s.instance 请在 instances 中声明 %s 为 %s", at, group, t[:idx])
						}
						key := group + "/" + t
						if links[key] {
							return fmt.Errorf("%s 与另一控件使用同一实例的相同部件，请新建独立实例", at)
						}
						links[key] = true
					}
				}
				if len(children) > 0 && t != "row" && t != "column" && t != "grid" && t != "group" && t != "container" {
					return fmt.Errorf("%s 只有容器能包含子控件", at)
				}
			}
			childKind := "node"
			if kind == "entry" {
				childKind = "entry"
			}
			if err := visit(children, at+".children", childKind, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(sequence(d["pages"]), "pages", "page", 0); err != nil {
		return err
	}
	nav, _ := d["navigation"].(map[string]any)
	if err := visit(sequence(nav["items"]), "navigation.items", "entry", 0); err != nil {
		return err
	}
	if err := visit(sequence(nav["children"]), "navigation.children", "node", 0); err != nil {
		return err
	}
	refs := d.Assets(nil)
	if len(refs) > 128 {
		return fmt.Errorf("单套主题最多引用 128 份素材")
	}
	for _, p := range refs {
		if !strings.HasPrefix(p, "assets/") || !fs.ValidPath(p) || !filepath.IsLocal(filepath.FromSlash(p)) || strings.ContainsAny(p, "\\:?#") {
			return fmt.Errorf("素材路径 %q 必须是 assets/ 下的相对路径", p)
		}
	}
	return d.CheckFormats(nil)
}

// CheckFormats 职责：按素材用途校验后缀；使用：导入与补选前；边界：文件头和解码尺寸另由媒体层核对。
func (d Document) CheckFormats(replacements map[string]string) error {
	var err error
	d.visitAssets(func(_ map[string]any, key, ref string, video bool) {
		if err != nil {
			return
		}
		name := ref
		if replacement, found := replacements[ref]; found {
			name = replacement
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		case ".mp4":
			if !video {
				err = fmt.Errorf("%s（%s）需要图片或动图，MP4 只能用作背景", ref, key)
			}
		default:
			err = fmt.Errorf("%s 格式不受支持，请使用 JPG、PNG、WebP、GIF 或背景视频 MP4", ref)
		}
	})
	return err
}

// sequence 职责：读取可选数组；使用：递归遍历；边界：缺省视为空列表。
func sequence(v any) []any { items, _ := v.([]any); return items }
