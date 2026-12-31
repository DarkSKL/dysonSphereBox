package harness

// 文件职责：集中编译和校验参数 Schema。
// 使用：注册时按文本复用，调用时只校验。边界：禁止加载外部引用，参数不超过一兆字节。

import (
	a "DysonSphereBox/agent/constant"
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// allowSchemaLoader 职责：拒绝非内联资源；使用：所有工具编译器；边界：不访问网络或磁盘。
type allowSchemaLoader struct{}

// Load 职责：拒绝外部引用；使用：编译未解析的资源；边界：不透传引用地址。
func (allowSchemaLoader) Load(string) (any, error) {
	return nil, errors.New("禁止外部 Schema 引用")
}

// schemaCache 职责：复用已编译契约；使用：同一注册表多次热替换；边界：不缓存业务参数。
type schemaCache struct{ sync.Map }

// compile 职责：编译内联输入契约；使用：创建注册项；边界：非法契约不能执行。
func (cache *schemaCache) compile(raw json.RawMessage) (*jsonschema.Schema, error) {
	key := string(raw)
	if value, ok := cache.Load(key); ok {
		return value.(*jsonschema.Schema), nil
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(allowSchemaLoader{})
	compiler.DefaultDraft(jsonschema.Draft2020)
	const uri = "https://agent.invalid/tool-schema.json"
	if err := compiler.AddResource(uri, doc); err != nil {
		return nil, err
	}
	schema, err := compiler.Compile(uri)
	if err != nil {
		return nil, err
	}
	actual, _ := cache.LoadOrStore(key, schema)
	return actual.(*jsonschema.Schema), nil
}

// validate 在身份与授权检查完成后共用一次解析，按声明顺序报告首条明确失败的断言。
func (e *entry) validate(raw json.RawMessage, names map[string]bool) *Failure {
	invalid := Denied(a.ToolErrorCodeInvalidArguments, Capability{})
	if e.Kind == GameQuery || e.Kind == GameStream {
		invalid.Error.Retryable = true
		invalid.Error.Action = "CORRECT_ARGUMENTS"
		invalid.Error.Message += "。请按契约核对后重新提供只读参数"
	}
	if e.schema == nil || len(raw) > 1<<20 || !json.Valid(raw) {
		return invalid
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if _, ok := value.(map[string]any); err != nil || !ok {
		return invalid
	}
	if err = e.schema.Validate(value); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			for len(ve.Causes) > 0 {
				ve = ve.Causes[0]
			}
			path := strings.Join(ve.InstanceLocation, "/")
			if path != "" && len(path) <= 128 {
				invalid.Error.Message += " 字段路径：" + strconv.QuoteToGraphic("/"+path)
			}
		}
		return invalid
	}
	for i, rule := range e.rules {
		if rule.Validate(value) != nil {
			invalid.Error.Message += " 参数规则（参考数据）：" + strconv.QuoteToGraphic(View{catalogNames: names}.FilterCatalogText(e.Skill.Rules[i].Message, nil))
			return invalid
		}
	}
	return nil
}

// AcceptsExample 只验证当前可见契约，不执行工具，也不授予调用权限。
func (v View) AcceptsExample(name string, raw json.RawMessage) bool {
	e := v.entries[name]
	return v.Enabled[name] && e != nil && e.validate(raw, v.catalogNames) == nil
}
