package build

// 文件职责：为单项规则提供私有的建筑工作副本，避免同一份大型建筑数组在每个规则中重新分配。
// 使用：只在校验通过、证明另行深复制之后归还清空的缓冲；边界：从不池化文档、几何快照、设备对象、报告或异常。

import (
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint"
)

// ruleBuildingScratch 职责：保存一次校验用的连续实体和参数；使用：全字段复制后逐一重绑可变切片；边界：不允许参数切片追加覆盖后一个建筑。
type ruleBuildingScratch struct {
	// records 职责：独占的建筑存储；使用：执行及回写核查；边界：归还前清除全部可达引用。
	records []blueprint.Building
	// parameters 职责：按建筑顺序保存参数值；使用：按原始长度切开；边界：不得引用源数组。
	parameters []int32
}

// idleRuleBuildings 职责：减少连续检查时的大数组分配；使用：一次借用只属于一条规则；边界：大图、异常与取消流程的数组由运行时回收。
var idleRuleBuildings sync.Pool

// borrowRuleBuildings 职责：取得清空的数组容器；使用：独占工作文档；边界：首次分配和缓存未命中等价。
func borrowRuleBuildings() *ruleBuildingScratch {
	if scratch, ok := idleRuleBuildings.Get().(*ruleBuildingScratch); ok {
		return scratch
	}
	return new(ruleBuildingScratch)
}

// copyDocument 职责：在不改变空值语义的前提下隔离整份规则输入；使用：其他字段执行原有显式深复制；边界：不用于最终快照或计量保留内存。
func (s *ruleBuildingScratch) copyDocument(c *finalizationCloner, source blueprint.Document) blueprint.Document {
	records := source.Buildings
	source.Buildings = nil
	doc := c.blueprintDocument(source)
	if records == nil {
		return doc
	}
	if len(records) == 0 {
		doc.Buildings = []blueprint.Building{}
		return doc
	}
	total := 0
	for i := range records {
		total += len(records[i].Parameters)
	}
	if cap(s.records) < len(records) {
		s.records = make([]blueprint.Building, len(records))
	}
	if cap(s.parameters) < total {
		s.parameters = make([]int32, total)
	}
	s.records = s.records[:len(records)]
	s.parameters = s.parameters[:total]
	copy(s.records, records)
	next := 0
	for i := range s.records {
		r := &s.records[i]
		if r.Parameters != nil {
			n := len(r.Parameters)
			if n == 0 {
				r.Parameters = []int32{}
			} else {
				dst := s.parameters[next : next+n : next+n]
				copy(dst, r.Parameters)
				r.Parameters = dst
				next += n
			}
		}
		r.RawTail = slices.Clone(r.RawTail)
	}
	doc.Buildings = s.records[:len(records):len(records)]
	return doc
}

// release 职责：在校验成功且已签发独立数据时释放暂存；使用：仅由当前证明持有者归还；边界：清除所有本轮内容，超过常见规模不继续保留。
func (s *ruleBuildingScratch) release() {
	if cap(s.records) > 8192 || cap(s.parameters) > 131072 {
		return
	}
	clear(s.records)
	clear(s.parameters)
	s.records = s.records[:0]
	s.parameters = s.parameters[:0]
	idleRuleBuildings.Put(s)
}
