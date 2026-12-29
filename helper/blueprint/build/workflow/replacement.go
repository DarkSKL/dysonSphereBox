package workflow

// 文件职责：在独立候选上从已验收内容派生新版本，同时保留原始输入依赖。
// 使用：原内容已被规则汇合消费，工具通过其下游的批准快照定稿。边界：不复活已消费的值，不保留旧版证明或编码权。

import (
	"fmt"
	"maps"
)

// replacementDependencies 职责：把依赖旧版内容的临时证明展开到仍有效的上游输入。
// 使用：持有实例锁且所有读版本核对完成时。边界：只处理本候选继承的已验收内容，原槽表和父候选保持只读。
func (s *StepContext) replacementDependencies(target slotID, inherited map[slotID]slot) (map[slotID]uint64, error) {
	inst := s.instance
	old, ok := inst.slots[target]
	if !ok || !old.consumed || s.region != "" || s.candidate < 0 || !inst.validationValid("") || inherited[target].version != old.version {
		return nil, fmt.Errorf("replacement requires inherited validated content")
	}
	// 正常失效规则决定哪些旧槽会被新版覆盖。不能直接依赖这些槽，否则形成 旧批准 → 新内容 → 旧批准 的环。
	upstream := &BlueprintInstance{slots: maps.Clone(inst.slots)}
	upstream.invalidate(map[slotID]bool{target: true})
	keep := make(map[slotID]uint64)
	visited := make(map[slotID]bool)
	pending := make([]slotID, 0, len(s.reads))
	for id := range s.reads {
		pending = append(pending, id)
	}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if visited[id] {
			continue
		}
		visited[id] = true
		if v, ok := upstream.slots[id]; ok {
			keep[id] = v.version
			continue
		}
		for parent := range inst.slots[id].deps {
			pending = append(pending, parent)
		}
	}
	if !visited[target] {
		return nil, fmt.Errorf("replacement input does not derive from the consumed content")
	}
	return keep, nil
}
