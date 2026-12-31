package agent

import (
	"DysonSphereBox/agent/harness"
	game "DysonSphereBox/agent/plugins/gamebridge"
)

// gameSkillHint 在失败时仅提示当前仍授权的资料入口，不回显反射文本。
func (s *AgentService) gameSkillHint(sessionID, toolName string) string {
	user, ok := s.gatewayUserID()
	if !ok || !s.gatewaySessionValid(sessionID) {
		return ""
	}
	v, err := s.capabilityView(sessionID)
	if err != nil || !v.Enabled[game.SkillTool] {
		return ""
	}
	knowledge := game.NewKnowledge(v)
	c, ok := knowledge.Resolve(toolName)
	if !ok {
		return ""
	}
	h := s.kernel.Load()
	if h == nil || h.rt.Version() != v.Version || !h.rt.Available(c.Name) || !h.rt.Available(game.SkillTool) {
		return ""
	}
	if s.beforeInvoke(nil, harness.InvokeRequest{UserID: user, SessionID: sessionID}, nil) != nil {
		return ""
	}
	return knowledge.Hint(c)
}
