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
	return r.edit(func(s *snapshot) error { s.hooks[id] = &hooks; return nil })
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

// ViewFor 职责：获取当前会话可见的模型目录；使用：提示词、历史和渐进发现；边界：按插件整体裁剪，隐藏项不参与组名枚举。
func (r *Runtime) ViewFor(sessionID string) View {
	s := r.current.Load()
	v := s.view()
	hidden := make(map[string]bool)
	for id := range s.hooks {
		if id != "" && !s.visible(id, sessionID) {
			hidden[id] = true
		}
	}
	v.Capabilities = slices.DeleteFunc(v.Capabilities, func(c Capability) bool {
		if hidden[c.PluginID] {
			delete(v.Enabled, c.Name)
			return true
		}
		return false
	})
	return v
}
