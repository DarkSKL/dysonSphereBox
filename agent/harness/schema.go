package harness

// 文件职责：集中编译和校验参数 Schema。
// 使用：注册时按文本复用，调用时只校验。边界：禁止加载外部引用，参数不超过一兆字节。

import (
	"bytes"
	"encoding/json"
	"errors"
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

// valid 职责：验证输入对象；使用：权限通过后、执行之前；边界：不泄露解析细节。
func (e *entry) valid(raw json.RawMessage) bool {
	if e.schema == nil || len(raw) > 1<<20 || !json.Valid(raw) {
		return false
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	_, object := value.(map[string]any)
	return err == nil && object && e.schema.Validate(value) == nil
}
