package harness

// 文件职责：随插件挂载一同注册钩子。
// 使用：插件在 Mount 期间提交管道。边界：与目录共享快照，关闭时在同一次发布中摘除。

import (
	"errors"
	"maps"
	"slices"
)

// RegisterHooks 职责：绑定插件钩子；使用：插件的 Mount；边界：不能替换宿主权限钩子。
func (r *Runtime) RegisterHooks(id string, hooks HookPipeline) error {
	r.mu.Lock()
	m := r.plugins[id]
	valid := id != "" && m != nil && m.mounting && !r.closed
	r.mu.Unlock()
	if !valid {
		return errors.New("只能为挂载中的插件注册钩子")
	}
	return r.edit(func(s *snapshot) error {
		if hooks.SelectContext != nil {
			for other, h := range s.hooks {
				if other != id && h.SelectContext != nil {
					return errors.New("上下文选择器已注册")
				}
			}
		}
		s.hooks[id] = &hooks
		return nil
	})
}

// pipelines 职责：按宿主优先、插件标识稳定排序；使用：回合和调用时；边界：只取本版本启用的注册项。
func (s *snapshot) pipelines() []*HookPipeline {
	result := make([]*HookPipeline, 0, len(s.hooks))
	for _, id := range slices.Sorted(maps.Keys(s.hooks)) {
		if id == "" || enabled(s.switches.Plugins, id) {
			result = append(result, s.hooks[id])
		}
	}
	return result
}

// visible 职责：限制本插件的会话范围；使用：发现与执行共用；边界：异常按不可见处理，不改变全局权限。
func (s *snapshot) visible(pluginID, sessionID string) (ok bool) {
	pipe := s.hooks[pluginID]
	if pipe == nil || pipe.VisibleInSession == nil {
		return true
	}
	if !enabled(s.switches.Plugins, pluginID) {
		return false
	}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return pipe.VisibleInSession(sessionID)
}

// HasVisibleCapability 为提示钩子复核单个插件的会话可见性，无须克隆资料和参数契约。
func (r *Runtime) HasVisibleCapability(sessionID, pluginID, exclude string) bool {
	snap := r.current.Load()
	if !snap.visible(pluginID, sessionID) {
		return false
	}
	for _, e := range snap.entries {
		if e.PluginID == pluginID && e.Name != exclude && snap.reason(e, 0) == "" {
			return true
		}
	}
	return false
}

// ViewFor 职责：获取当前会话可见的模型目录；使用：提示词、历史和渐进发现；边界：按插件整体裁剪，隐藏项不参与组名枚举。
func (r *Runtime) ViewFor(sessionID string) View {
	v, _ := r.RefreshSessionView(sessionID, View{})
	return v
}

// RefreshSessionView 保持同一运行的目录投影。每轮复核会话可见性、连接代次与权限，
// 仅复用未被宿主修改的同代视图。内核仍逐调用重新授权。
func (r *Runtime) RefreshSessionView(sessionID string, previous View) (View, bool) {
	s := r.current.Load()

	hidden := make(map[string]bool)
	for id := range s.hooks {
		if id != "" && !s.visible(id, sessionID) {
			hidden[id] = true
		}
	}
	if previous.Enabled != nil && previous.Version == s.version {
		same := true
		for name, e := range s.entries {
			prior, exists := previous.Enabled[name]
			if exists != (!hidden[e.PluginID] && !s.policy.hidden(e.Capability)) || exists && prior != (s.reason(e, 0) == "") {
				same = false
				break
			}
		}
		if same {
			return previous, false
		}
	}
	v := s.view()
	v.Capabilities = slices.DeleteFunc(v.Capabilities, func(c Capability) bool {
		if hidden[c.PluginID] {
			delete(v.Enabled, c.Name)
			return true
		}
		return false
	})
	return v, true
}
