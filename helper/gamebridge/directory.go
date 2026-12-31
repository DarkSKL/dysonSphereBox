package gamebridge

// 文件职责：从一次完整目录构建不可变的名称索引。
// 使用：连接内查询、订阅和审批复核。边界：目录与动态编号只在创建它的连接有效。

import (
	"fmt"
	"slices"
)

// binding 职责：关联稳定契约和本连接编号；使用：按名称解析调用；边界：不落盘，不跨连接沿用。
type binding struct {
	capability Capability
	opcode     int
}

// directory 职责：保证原目录、能力投影及索引原子替换；使用：连接持有一个不可变指针；边界：不存放调用方私有状态。
type directory struct {
	catalog      Catalog
	capabilities []Capability
	byName       map[string]binding
}

// indexCatalog 职责：一次性创建名称索引；使用：分页全部成功后；边界：依赖 fetchCatalog 的编号和唯一性校验。
func indexCatalog(c Catalog) *directory {
	d := &directory{catalog: c, capabilities: catalogCapabilities(c), byName: make(map[string]binding, len(c.Services))}
	for i, capability := range d.capabilities {
		item := c.Services[i]
		d.byName[capability.Name] = binding{capability: capability, opcode: int(item["opcode"].(float64))}
	}
	return d
}

// lookup 职责：按预期能力类型查编号；使用：业务调用前；边界：不能把动作或流当作只读查询发送。
func (d *directory) lookup(name, kind string) (binding, error) {
	b, ok := d.byName[name]
	if !ok {
		return binding{}, fmt.Errorf("游戏工具不存在：%s", name)
	}
	if b.capability.Kind != kind || b.capability.invalid {
		return binding{}, fmt.Errorf("游戏工具类型或契约无效：%s", name)
	}
	return b, nil
}

// clone 职责：返回原始目录的独立副本；使用：兼容 ListTools；边界：保留未识别的第三方扩展字段。
func (c Catalog) clone() Catalog {
	c.Services = slices.Clone(c.Services)
	for i, item := range c.Services {
		c.Services[i] = cloneObject(item)
	}
	return c
}

// clone 职责：隔离标签和各类 Schema；使用：公开能力或预演契约；边界：调用方不能改写缓存中的权限依据。
func (c Capability) clone() Capability {
	c.Skill = c.Skill.clone()
	c.Tags = slices.Clone(c.Tags)
	c.InputSchema = slices.Clone(c.InputSchema)
	c.OutputSchema = slices.Clone(c.OutputSchema)
	c.PreviewSchema = slices.Clone(c.PreviewSchema)
	c.SampleSchema = slices.Clone(c.SampleSchema)
	return c
}

// list 职责：独立复制能力列表；使用：注册中心与只读展示；边界：离线返回空列表。
func (d *directory) list() []Capability {
	if d == nil {
		return []Capability{}
	}
	result := make([]Capability, len(d.capabilities))
	for i, capability := range d.capabilities {
		result[i] = capability.clone()
	}
	return result
}

// publishedDirectory 职责：获取最近一次完整发布的目录；使用：返回不可变视图；边界：首次会话核对前不对外暴露握手中间状态。
func (m *Manager) publishedDirectory() *directory {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.ready {
		return nil
	}
	return m.directory
}

// ListCapabilities 职责：读取已就绪的能力目录；使用：插件装配和 Wails 展示；边界：不主动发起握手。
func (m *Manager) ListCapabilities() []Capability {
	return m.publishedDirectory().list()
}

// CapabilitySnapshot 把目录与当前连接绑定。代次变化立即失效，无需等待异步热更新事件。
func (m *Manager) CapabilitySnapshot() ([]Capability, func() bool) {
	d := m.publishedDirectory()
	return d.list(), func() bool {
		m.mu.RLock()
		defer m.mu.RUnlock()
		return d != nil && m.ready && !m.stale && m.directory == d && m.connection != nil && d.catalog.generation == m.connection.changes.Load()
	}
}

// CapabilityInfo 职责：直接投影已解码的 Schema 对象；使用：前端按需读取；边界：校正旧目录的默认值并复制嵌套字段，不做二次 JSON 编解码。
// 文档和专题只经插件当前会话的授权资料入口读取。列表不复制或传递整套正文。
func (m *Manager) CapabilityInfo() []CapabilityInfo {
	d := m.publishedDirectory()
	if d == nil {
		return []CapabilityInfo{}
	}
	items := make([]CapabilityInfo, len(d.capabilities))
	for i, c := range d.capabilities {
		schema := func(key string) map[string]any {
			raw, _ := d.catalog.Services[i][key].(map[string]any)
			return cloneObject(raw)
		}
		items[i] = CapabilityInfo{
			Name: c.Name, Kind: c.Kind, Description: c.Description, Provider: c.Provider,
			Major: c.Major, RequiresSession: c.RequiresSession, Effect: c.Effect, Delivery: c.Delivery,
			Domain: c.Domain, Tags: slices.Clone(c.Tags), RiskLevel: c.RiskLevel, AllowDuringThreat: c.AllowDuringThreat,
			InputSchema: schema("inputSchema"), OutputSchema: schema("outputSchema"),
			PreviewSchema: schema("previewSchema"), SampleSchema: schema("sampleSchema"),
		}
	}
	return items
}
