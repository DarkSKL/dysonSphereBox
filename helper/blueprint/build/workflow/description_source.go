package workflow

// 文件职责：为真实任务提供按需读取的冻结图。使用：生成器在装载后交给日志。
// 边界：不公开可执行计划，不按用户提交的描述或字符串指纹认定两个计划相同。

import "weak"

// DescriptionSource 职责：只读引用本次装载的计划。使用：在登记回调内取得身份或独立描述。
// 边界：只供同步调用，日志不持有此对象。零值不能作为有效图使用。
type DescriptionSource struct {
	plan *Plan
}

// DescriptionKey 职责：标记同一份编译实例。使用：仅用于进程内相等比较。
// 边界：弱引用不延长旧配置寿命，即使回收后地址被复用，两个身份也不同。
type DescriptionKey struct {
	plan weak.Pointer[Plan]
}

// DescriptionSource 职责：提供当前计划的只读入口。使用：实际执行前的日志登记。边界：不展开调用树，不替换或修改计划。
func (p *Plan) DescriptionSource() DescriptionSource {
	return DescriptionSource{plan: p}
}

// Identity 职责：返回编译实例的身份和完整依赖指纹。使用：只在两者均匹配时复用已登记的不可变字节。
// 边界：外部仅传指纹不能构造身份，空计划返回零值。
func (s DescriptionSource) Identity() (DescriptionKey, string) {
	if s.plan == nil {
		return DescriptionKey{}, ""
	}
	return DescriptionKey{plan: weak.Make(s.plan)}, s.plan.Fingerprint()
}

// Describe 职责：从实际计划生成独立的完整图。使用：未命中同一编译实例时按需展开。边界：不缓存可变数据，空计划返回空描述。
func (s DescriptionSource) Describe() PlanDescription {
	if s.plan == nil {
		return PlanDescription{}
	}
	return s.plan.Describe()
}
