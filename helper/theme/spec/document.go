package spec

// 文件职责：解析主题 v1 的声明式界面与素材引用。使用：文件预览、设计器和正式应用。边界：不读用户文件，不执行描述中的代码。

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// MaxBytes 职责：限制配置大小；使用：打开文件和解析前；边界：素材单独限制。
const MaxBytes = 2 << 20

// schemaJSON 职责：两种制作方式共用的结构规范；使用：本机校验和开放手册；边界：用户的 $schema 仅供外部编辑器补全。
//
//go:embed theme.schema.json
var schemaJSON []byte

// catalogJSON 职责：受信任的官方页面与部件目录；使用：跨字段检查；边界：配置文件不能扩展动作或引入组件。
//
//go:embed catalog.json
var catalogJSON []byte

// documentSchema 职责：编译内置规范；使用：首次解析；边界：只装载嵌入的规范，不解析用户提供的外部引用。
var documentSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	raw, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	const name = "urn:dsbox:theme:1"
	if err = c.AddResource(name, raw); err != nil {
		return nil, err
	}
	return c.Compile(name)
})

// Document 职责：持有通过校验的 JSON 对象；使用：仅替换素材相对路径和标题；边界：不携带用户或文件系统身份。
type Document map[string]any

// JSON 职责：序列化已校验文档；使用：生成预览与存档；边界：调用方只写入字符串或解析后的值。
func (d Document) JSON() string { b, _ := json.Marshal(d); return string(b) }

// Title 职责：读取去除边缘空白的作品名称；使用：列表与预览；边界：缺省用未命名主题。
func (d Document) Title() string {
	if name := strings.TrimSpace(field(d, "name")); name != "" {
		return name
	}
	return "未命名主题"
}

// Parse 职责：先检查 JSON 深度和字段，再检查业务引用；使用：所有配置入口；边界：拒绝重复键、未知控件、失效目标和过量节点。
// 逻辑流：1. 限制输入并解析 => 2. 校验内置 Schema => 3. 校验页面和实例关系 => 4. 输出可替换素材的对象。
func Parse(text string) (Document, error) {
	if len(text) > MaxBytes || !utf8.ValidString(text) {
		return nil, errors.New("主题配置应为不超过 2 MiB 的 UTF-8 文件")
	}
	text = strings.TrimPrefix(text, "\ufeff")
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	v, err := readValue(decoder, 0)
	if err == nil {
		if _, tail := decoder.Token(); tail != io.EOF {
			err = errors.New("根对象后有多余内容")
		}
	}
	if err != nil {
		at := int(decoder.InputOffset())
		var se *json.SyntaxError
		if errors.As(err, &se) {
			at = int(se.Offset)
		}
		start := text[:min(at, len(text))]
		return nil, fmt.Errorf("JSON 第 %d 行、第 %d 列附近有误（%v）", 1+strings.Count(start, "\n"), 1+utf8.RuneCountInString(start[strings.LastIndex(start, "\n")+1:]), err)
	}
	d, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("主题文件的最外层应为 JSON 对象")
	}
	if version, ok := d["version"].(json.Number); !ok || version != "1" {
		return nil, errors.New("version 需要填写数字 1。若作品来自更新版本，请先升级盒子")
	}
	// 在 Schema 的通用 contains 错误前给出可直接操作的中文提示。所有作品、草稿、导入与应用共用此入口。
	if err = checkTitleBar(d); err != nil {
		return nil, err
	}
	s, err := documentSchema()
	if err != nil {
		return nil, fmt.Errorf("无法载入主题规范：%w", err)
	}
	if err = s.Validate(d); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			for len(ve.Causes) > 0 {
				ve = ve.Causes[0]
			}
			return nil, fmt.Errorf("字段 %s 不符合主题规范，请检查名称、类型和取值范围（%.300s）", strings.Join(append([]string{"$"}, ve.InstanceLocation...), "."), ve.Error())
		}
		return nil, err
	}
	if err = checkDocument(d); err != nil {
		return nil, err
	}
	return d, nil
}

// readValue 职责：构造有界 JSON 树并识别同名键；使用：Parse；边界：不做字符串求值或隐式类型转换。
func readValue(d *json.Decoder, depth int) (any, error) {
	if depth > 40 {
		return nil, errors.New("容器嵌套过深")
	}
	value, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch value {
	case json.Delim('{'):
		m := map[string]any{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return nil, e
			}
			key, ok := k.(string)
			if !ok {
				return nil, errors.New("缺少字段名")
			}
			if _, found := m[key]; found {
				return nil, fmt.Errorf("字段 %.80s 重复", key)
			}
			m[key], e = readValue(d, depth+1)
			if e != nil {
				return nil, e
			}
		}
		_, err = d.Token()
		return m, err
	case json.Delim('['):
		a := []any{}
		for d.More() {
			item, e := readValue(d, depth+1)
			if e != nil {
				return nil, e
			}
			a = append(a, item)
		}
		_, err = d.Token()
		return a, err
	}
	return value, nil
}

// visitAssets 职责：按规范中定义的位置遍历素材；使用：校验和替换；边界：实例名或文本即使叫 source、poster 也不作为路径。
func (d Document) visitAssets(fn func(m map[string]any, key, path string, video bool)) {
	var walk func(any, string)
	walk = func(v any, parent string) {
		switch item := v.(type) {
		case map[string]any:
			for k, val := range item {
				if s, ok := val.(string); ok && (parent == "background" && (k == "source" || k == "poster") || parent == "props" && k == "source") {
					fn(item, k, s, parent == "background" && k == "source")
				} else {
					walk(val, k)
				}
			}
		case []any:
			for _, child := range item {
				walk(child, parent)
			}
		}
	}
	walk(map[string]any(d), "")
}

// Assets 职责：收集或替换素材路径；使用：预览暂存、复制、加载和回收；边界：同一文件仅计一次。
func (d Document) Assets(replace map[string]string) []string {
	seen := map[string]bool{}
	var paths []string
	d.visitAssets(func(m map[string]any, key, ref string, video bool) {
		if !seen[ref] {
			paths = append(paths, ref)
			seen[ref] = true
		}
		if next, ok := replace[ref]; ok {
			m[key] = next
		}
	})
	return paths
}
