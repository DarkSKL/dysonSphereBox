package saveanalysis

// 文件职责：把当前快照的原版轨道树转换为只读运输数据。
// 使用：规划工作区建立候选天体。边界：不读取地形、资源或存档之外的星系。

// PlanningOrbit 职责：给出恒星到主行星、主行星到卫星的径向范围，单位均为游戏米。
// 使用：两端主行星 ID 相同则共享绕恒星公转。边界：主行星自身的第二段恒为零；缺失或嵌套父链不推断。
func (s *Snapshot) PlanningOrbit(id int64) (primaryID int64, stellar, lunar [2]float64, ok bool) {
	if s == nil || id <= 0 {
		return
	}
	p, found := s.terrainPlanets[id]
	if !found || int64(p.ID) != id || p.StarID <= 0 {
		return
	}
	parent := p
	if p.ParentPlanetID != 0 {
		parent, found = s.terrainPlanets[int64(p.ParentPlanetID)]
		if !found || parent.ID <= 0 || parent.ID != p.ParentPlanetID || parent.ParentPlanetID != 0 || parent.StarID != p.StarID {
			return
		}
		lunar, found = p.OrbitRadiusMeters(parent)
		if !found {
			return
		}
	}
	stellar, found = parent.OrbitRadiusMeters(parent)
	if !found {
		return
	}
	return int64(parent.ID), stellar, lunar, true
}
