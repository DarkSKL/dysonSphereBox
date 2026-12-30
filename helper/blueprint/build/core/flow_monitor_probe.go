package build

// 文件职责：在同一次监测器安装中复用不可变的带链关系，减少逐点建立全图索引的工作。
// 使用：每个坐标阶段和传送带集合独占一个工作区。边界：只复用来向与同位宿主，装配期间逐次检测所有新增障碍。

// monitorPredecessor 职责：保留最后登记的前驱及是否合流。使用：斜率与切线需要唯一来向，胶囊沿用原登记顺序。
// 边界：没有前驱时 last 为空，合流节点不得按单一来向确定朝向。
type monitorPredecessor struct {
	last     *placed
	multiple bool
}

// flowMonitorProbe 职责：缓存一组带链的静态关系。使用：首次选择宿主时创建，遇到没有显式绑定的监测器再按精确坐标建表。
// 边界：没有宿主或有多条同位带时均返回空，禁止合并近似坐标。
type flowMonitorProbe struct {
	incoming map[*placed]monitorPredecessor
	hosts    map[vector]*placed
}

// prepare 职责：按实体登记顺序索引带段。使用：首个候选带节的检查。边界：分拣器或建筑到带的输出不充当传送带来向。
func (probe *flowMonitorProbe) prepare(existing []*placed) {
	probe.incoming = make(map[*placed]monitorPredecessor, len(existing))
	for _, p := range existing {
		target := p.output
		if target != nil && surfaceIsBelt(p.record.ItemID) && surfaceIsBelt(target.record.ItemID) {
			probe.incoming[target] = monitorPredecessor{last: p, multiple: probe.incoming[target].last != nil}
		}
	}
}

// uniqueHost 职责：为旧监测记录恢复唯一宿主。使用：仅在没有显式宿主的情况下按坐标匹配。
// 边界：一旦同一坐标出现多次，即使遇到第三根传送带也不能重新选定。
func (probe *flowMonitorProbe) uniqueHost(at vector, existing []*placed) *placed {
	if probe.hosts == nil {
		probe.hosts = make(map[vector]*placed, len(probe.incoming))
		for _, p := range existing {
			if !surfaceIsBelt(p.record.ItemID) {
				continue
			}
			if _, found := probe.hosts[p.a]; found {
				probe.hosts[p.a] = nil
			} else {
				probe.hosts[p.a] = p
			}
		}
	}
	return probe.hosts[at]
}
