package gamebridge

// 文件职责：把常驻桥的反射目录投影到内存注册表。
// 使用：由服务装配管理器、动作和回执回调。边界：无独立端点，不持有数据库或 UI 对象。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/toolkit"
	bridge "DysonSphereBox/helper/gamebridge"
)

// ID 职责：标识游戏桥插件；使用：持久化开关；边界：与能力提供方独立。
const ID = "gamebridge"

// Deps 职责：提供游戏桥、动作仲裁与事件转发；使用：统一装配；边界：不能创建第二条连接。
type Deps struct {
	Visible func(string) bool                                                                            // 发现与执行共用宿主归属校验。
	Manager *bridge.Manager                                                                              // 应用拥有连接。
	Action  func(context.Context, harness.InvokeRequest, bridge.Capability, map[string]any) (any, error) // 授权回调。
	OnEvent func(bridge.BridgeEvent)                                                                     // 业务回执和审批失效。
}

// Plugin 职责：管理桥接插件的监听生命周期；使用：Runtime 串行启停；边界：不拥有游戏桥生命周期。
type Plugin struct {
	Deps
	done chan struct{}
}

// New 职责：封装注入的依赖；使用：统一入口；边界：不访问网络和数据库。
func New(deps Deps) *Plugin { return &Plugin{Deps: deps} }

// Manifest 职责：声明稳定元数据；使用：注册及设置；边界：默认启用仍按只读策略运行。
func (*Plugin) Manifest() harness.PluginMeta {
	return harness.PluginMeta{ID: ID, Name: "游戏桥", Description: "按当前游戏连接发现查询、实时流与受控动作", Category: "game", DefaultEnabled: true}
}

// Mount 职责：先订阅再读目录；使用：启动与重新开启；边界：掉线后清空，订阅溢出时重订并回补当前目录。
func (p *Plugin) Mount(ctx context.Context, rt *harness.Runtime) error {
	if p.Manager == nil {
		return errors.New("缺少游戏桥管理器")
	}
	if err := rt.RegisterHooks(ID, harness.HookPipeline{VisibleInSession: p.Visible, BeforeTurn: func(_ context.Context, q harness.InvokeRequest) string { return p.beforeTurn(rt, q) }}); err != nil {
		return err
	}
	events, stop := p.subscribe()
	if err := p.refresh(rt); err != nil {
		stop()
		return err
	}
	p.done = make(chan struct{})
	go func() {
		defer close(p.done)
		defer func() { stop(); _ = rt.ReplaceCapabilities(ID, nil) }()
		for {
			select {
			case <-ctx.Done():
				return
			case e, open := <-events:
				if !open {
					stop()
					if ctx.Err() != nil {
						return
					}
					events, stop = p.subscribe()
					_ = p.refresh(rt)
					continue
				}
				switch e.Type {
				case bridge.Disconnected:
					rt.Events.Publish(harness.Event{Topic: "game.session", ID: e.SessionID, Version: e.ControlEpoch})
					_ = rt.ReplaceCapabilities(ID, nil)
				case bridge.CatalogChanged:
					if err := p.refresh(rt); err != nil {
						_ = rt.ReplaceCapabilities(ID, nil)
					}
				case bridge.ThreatPreempted:
					rt.Events.Publish(harness.Event{Topic: "game.threat", ID: e.SessionID, State: "active", Version: e.ControlEpoch})
				case bridge.ThreatChanged:
					state := "clear"
					if e.Data["incomplete"] == true {
						state = "incomplete"
					} else if e.Data["active"] == true {
						state = "active"
					}
					rt.Events.Publish(harness.Event{Topic: "game.threat", ID: e.SessionID, State: state, Version: e.ControlEpoch})
					continue
				case bridge.TelemetryEvent:
					rt.Events.Publish(harness.Event{Topic: "game.event", ID: e.Name, Version: e.ControlEpoch})
					continue
				case bridge.SummaryChanged:
					rt.Events.Publish(harness.Event{Topic: "game.summary", ID: e.SessionID, Version: e.ControlEpoch})
					continue
				case bridge.SessionChanged:
					rt.Events.Publish(harness.Event{Topic: "game.session", ID: e.SessionID, Version: e.ControlEpoch})
				}
				if p.OnEvent != nil {
					p.OnEvent(e)
				}
			}
		}
	}()
	return nil
}

// subscribe 职责：筛选控制事件；使用：挂载和回补；边界：高频样本只进管理器缓存。
func (p *Plugin) subscribe() (<-chan bridge.BridgeEvent, func()) {
	return p.Manager.Subscribe(bridge.CatalogChanged, bridge.SessionChanged, bridge.ThreatPreempted, bridge.ActionCompleted, bridge.Disconnected, bridge.ThreatChanged, bridge.SummaryChanged, bridge.TelemetryEvent)
}

// Unmount 职责：等待监听协程退订；使用：Runtime 已取消挂载上下文后；边界：连接随应用存活。
func (p *Plugin) Unmount(ctx context.Context) error {
	if p.done == nil {
		return nil
	}
	select {
	case <-p.done:
		p.done = nil
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// toolName 职责：生成模型兼容的唯一别名；使用：短名转义，长名加稳定摘要；边界：注册表双向保留原名并拒绝碰撞。
func toolName(name string) string {
	alias := "gb_" + strings.NewReplacer("_", "__", ".", "_").Replace(name)
	if len(alias) <= 64 {
		return alias
	}
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("%s_%x", alias[:30], sum[:16])
}

// capabilityLabel 只在内置文档首行存在明确中文一级标题时用于展示。
// 调用、权限、提示与持久化仍使用原名或别名，旧目录与第三方不解析标题。
func capabilityLabel(c bridge.Capability) string {
	if c.Skill == nil || !toolkit.BuiltinGame(harness.Capability{Provider: c.Provider}) {
		return c.Name
	}
	first, _, _ := strings.Cut(c.Skill.Guide, "\n")
	title, ok := strings.CutPrefix(strings.TrimSpace(strings.TrimPrefix(first, "\ufeff")), "# ")
	if !ok || strings.IndexFunc(title, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
		return c.Name
	}
	return toolkit.Shorten(strings.Join(strings.Fields(title), " "), 32)
}

// group 职责：划分小粒度发现组；使用：优先使用合法领域提示，再按命名空间推导；边界：第三方不会混入核心组。
func group(c bridge.Capability) string {
	domain := c.Domain
	if domain == "" {
		domain, _, _ = strings.Cut(strings.TrimPrefix(c.Name, c.Provider+"."), ".")
	}
	if c.Provider != "game" && c.Provider != "assist" && c.Provider != "forbidden" {
		return "game_mod_" + domain
	}
	return "game_" + domain
}

// refresh 职责：投影当前真实反射目录；使用：连接或热更新；边界：不接受无效提供方，编号只由 Manager 解析。
func (p *Plugin) refresh(rt *harness.Runtime) error {
	var items []harness.Capability
	catalog, current := p.Manager.CapabilitySnapshot()
	hasSkill := false
	for _, c := range catalog {
		if c.ProviderID() == "" {
			continue
		}
		kind := map[string]harness.Kind{"query": harness.GameQuery, "action": harness.GameAction, "stream": harness.GameStream}[c.Kind]
		hasSkill = hasSkill || c.Skill != nil
		items = append(items, harness.Capability{
			Skill: projectSkill(c.Skill), CatalogCurrent: current,
			Name: c.Name, ToolName: toolName(c.Name), DisplayName: capabilityLabel(c), Description: c.Description, PluginID: ID, Group: group(c), GroupName: "游戏操作", Kind: kind,
			Domain: c.Domain, Provider: c.Provider, Major: c.Major, ReadOnly: c.Kind != "action", Destructive: c.Kind == "action",
			RequiresSession: c.RequiresSession, Effect: c.Effect, AllowDuringThreat: c.AllowDuringThreat, RiskLevel: c.RiskLevel, Tags: c.Tags, InputSchema: c.InputSchema,
			Handler: func(ctx context.Context, q harness.InvokeRequest) (any, error) {
				var args map[string]any
				decoder := json.NewDecoder(bytes.NewReader(q.Arguments))
				decoder.UseNumber()
				if err := decoder.Decode(&args); err != nil {
					return nil, err
				}
				switch kind {
				case harness.GameQuery:
					return p.Manager.Query(ctx, c.Name, args, c)
				case harness.GameStream:
					return p.Manager.ReadStream(ctx, c, args)
				case harness.GameAction:
					if p.Action != nil && q.Stage != harness.Readonly {
						return p.Action(ctx, q, c, args)
					}
				}
				return nil, errors.New("能力未授权")
			},
		})
	}
	if hasSkill {
		items = append(items, skillReader(rt, current))
	}
	return rt.ReplaceCapabilities(ID, items)
}

// beforeTurn 职责：注入最小内存现场摘要；使用：模型每轮准备；边界：未挂载、离线或没有可用能力时零注入，不查询游戏。
func (p *Plugin) beforeTurn(rt *harness.Runtime, q harness.InvokeRequest) string {
	s := p.Manager.Snapshot()
	if s.State != bridge.ConnectedIngame {
		return ""
	}
	if !rt.HasVisibleCapability(q.SessionID, ID, SkillTool) {
		return ""
	}
	location := locationHint(s)
	threat := "旧桥未提供遥测"
	if s.TelemetrySupported {
		switch {
		case s.Threat == nil || s.Threat.Incomplete:
			threat = "读数不完整，写入暂停"
		case s.Threat.Active:
			threat = "敌情警报，普通动作冻结"
		default:
			threat = "无警报"
		}
	}
	summary := ""
	if current := s.Summary; current != nil {
		if current.Mecha != nil {
			if current.Mecha.EnergyRatio != nil {
				summary += fmt.Sprintf("机甲能量 %.0f%%。", *current.Mecha.EnergyRatio*100)
			}
			if current.Mecha.InventoryUsed != nil && current.Mecha.InventorySize != nil {
				summary += fmt.Sprintf("背包 %d/%d。", *current.Mecha.InventoryUsed, *current.Mecha.InventorySize)
			}
		}
		if current.LocalPower != nil && current.LocalPower.Shortage {
			summary += "本地缺电。"
		}
		if current.Research != nil && current.Research.Progress != nil {
			summary += fmt.Sprintf("科研进度 %.0f%%。", *current.Research.Progress*100)
		}
	}
	return fmt.Sprintf("\n游戏现场 %s，%s/%s，%s。%s权限 %s。现场值优先，标识只取当前观测，禁照抄示例。approval_required 尚待批准。", location, s.Session.Mode, s.Session.Phase, threat, summary, q.Stage)
}

// locationHint 以已校验的当前会话为准，旧摘要不能把太空误报为某颗星球。
func locationHint(s bridge.BridgeSnapshot) string {
	location := "太空或过渡中，无可用 planetId"
	if id := s.Session.PlanetID; id != nil && *id > 0 {
		location = fmt.Sprintf("planetId=%d", *id)
		if s.Summary != nil && strings.TrimSpace(s.Summary.PlanetName) != "" {
			location += " 星球名" + strconv.QuoteToGraphic(toolkit.Shorten(strings.Join(strings.Fields(s.Summary.PlanetName), " "), 48))
		}
	}

	return location
}
