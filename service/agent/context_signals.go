package agent

// 文件职责：将当前作用域的内存观察转换为可见目录关联。使用：有选择器且开关开启后。
// 边界：只读现有快照，不调用工具、不保留目标正文、参数值、地名及私有记录。

import (
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/plugins/coordinator"
	game "DysonSphereBox/agent/plugins/gamebridge"
	bridge "DysonSphereBox/helper/gamebridge"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// signalMatches 职责：令来源只引用可执行只读项；使用：目录关联；边界：不复制原句，最多三项。
func (p *turnProjection) signalMatches(source, kind string, match func(harness.ContextCandidate) bool) {
	signal := harness.ContextSignal{Source: source, Kind: kind}
	for _, c := range p.input.Candidates {
		if c.Kind != harness.GameQuery && c.Kind != harness.BoxRead {
			continue
		}
		if !match(c) {
			continue
		}
		signal.Terms = append(signal.Terms, c.ID)
		if len(signal.Terms) == 3 {
			break
		}
	}
	if len(signal.Terms) > 0 {
		p.input.Signals = append(p.input.Signals, signal)
	}
}

// projectBoard 职责：在内存匹配验收条件；使用：活跃且可见的前台目标；边界：无规划或缺权限则跳过。
func (p *turnProjection) projectBoard(b coordinator.Blackboard) {
	if !b.Enabled || b.SessionID != p.input.Scope.SessionID || b.PlanEpoch != p.input.Revision.PlanEpoch || b.Status != "ready" {
		return
	}
	for _, step := range b.Stages {
		if step.Status == "done" {
			continue
		}
		context := strings.ToLower(b.Objective + " " + step.Title + " " + step.Acceptance)
		p.signalMatches("plan:active", "constraint", func(c harness.ContextCandidate) bool {
			for _, term := range append([]string{c.ToolName, c.DisplayName}, c.Tags...) {
				if utf8.RuneCountInString(term) >= 3 && strings.Contains(context, strings.ToLower(term)) {
					return true
				}
			}
			return false
		})
		break
	}
}

// projectTelemetry 职责：复核当前游戏位置与采样完整性；使用：已有内存遥测；边界：只投影 BeforeTurn 以外的信号类别。
func (p *turnProjection) projectTelemetry(s bridge.BridgeSnapshot) {
	observation := s.Summary
	rev := p.input.Revision
	if s.State != bridge.ConnectedIngame || !s.TelemetrySupported || observation == nil || observation.SessionID == "" || observation.SessionID != rev.GameSessionID || s.Session.SessionID != rev.GameSessionID || s.ControlEpoch != rev.ControlEpoch || uint64(s.CatalogRevision) != rev.Catalog || observation.Tick == "" {
		return
	}
	planet, current := observation.PlanetID, s.Session.PlanetID
	if (planet == nil) != (current == nil) || planet != nil && *planet != *current {
		return
	}
	if planet != nil && strconv.Itoa(*planet) != rev.Location {
		return
	}
	terms := observedKeys(reflect.ValueOf(observation), 0, nil)
	if len(terms) == 0 {
		return
	}
	p.signalMatches("observation:current", "scene", func(c harness.ContextCandidate) bool {
		if c.Kind != harness.GameQuery || p.candidates[c.ID].PluginID != game.ID {
			return false
		}
		for _, term := range terms {
			if slices.Contains(c.Tags, term) || slices.Contains(c.Fields, term) {
				return true
			}
		}
		return false
	})
}

// collectSignals 职责：按开关、会话和权限关联只读来源；使用：准备增强输入；边界：零主动桥通信。
func (t *contextTurn) collectSignals(p *turnProjection, v harness.View, flags map[string]bool) {
	s := t.owner
	if !t.rt.HasSelector(t.scope.SessionID, v.Version) {
		return
	}

	if flags["sharedContext"] && slices.ContainsFunc(v.Capabilities, func(c harness.Capability) bool {
		return c.PluginID == coordinator.ID && c.Kind == harness.Coordination && v.Enabled[c.Name] && v.Exposed(c) && !c.Hidden
	}) {
		if board, err := s.coord.Snapshot(t.scope.SessionID); err == nil {
			p.projectBoard(board)
		}
	}
	if flags["perception"] && t.rt.HasVisibleCapability(t.scope.SessionID, game.ID, game.SkillTool) {
		p.projectTelemetry(s.gameManager().Snapshot())
	}
}

// observedKeys 职责：投影实际存在的无值字段名；使用：仅内存遥测结构；边界：排除身份、时间、名称和外部任意对象，限制递归和输出。
func observedKeys(v reflect.Value, depth int, names []string) []string {
	if depth > 3 || len(names) >= 64 {
		return names
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return names
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return names
	}
	typ := v.Type()
	for i := 0; i < v.NumField() && len(names) < 64; i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" || name == "-" || len(name) > 48 {
			continue
		}
		lower := strings.ToLower(name)
		if slices.ContainsFunc([]string{"id", "ref", "name", "session", "time", "clock", "tick", "epoch", "secret", "password", "token", "auth", "key", "path", "credential"}, func(part string) bool { return strings.HasSuffix(lower, part) }) {
			continue
		}
		value := v.Field(i)
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				continue
			}
			value = value.Elem()
		}
		switch value.Kind() {
		case reflect.Struct:
			names = observedKeys(value, depth+1, names)
		case reflect.Int, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint64, reflect.Float32, reflect.Float64, reflect.Bool:
			if depth > 0 && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}
