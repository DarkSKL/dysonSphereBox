package engine

// 文件职责：推导旧版减法随机流的分段仿射表。使用：用于长流初始化和短流跳读。边界：所有回绕均与阶段二的有符号减法一致。

import (
	"math"
	"sync"
)

// affine 职责：表示常数加种子乘斜率。使用：初始化环和前缀表共用。边界：两个系数都在模数以下。
type affine struct{ base, slope uint32 }

// at 职责：计算仿射余数。使用：快速取任意状态。边界：乘加小于模数平方，一次折叠后再减一次模数即可。
func (a affine) at(seed uint32) int32 {
	v := uint64(seed)*uint64(a.slope) + uint64(a.base)
	return randDiff(int32((v&math.MaxInt32)+(v>>31)), math.MaxInt32)
}

// randTable 职责：缓存一类回绕路径的仿射系数。使用：先构造环再向前推演。边界：仅短序列读取前二百五十六项。
type randTable struct {
	state  [55]affine
	prefix [256]affine
}

// randTables 职责：保存四类回绕路径。使用：全局一次构造。边界：首轮两个判别值独立于校正项。
var randTables, first24, first31 = buildRandTables()

// buildRandTables 职责：用零、一两条规范流求截距和斜率。使用：包初始化时调用。边界：校正施加在首轮第 24 和 55 个减法后。
// 逻辑流：构造四种溢出组合，记录分支判别用原值，再对环和前缀分别作模差。
func buildRandTables() (tables [4]randTable, x, y affine) {
	pair := func(a, b int32) affine { return affine{uint32(a), uint32(randDiff(b, a))} }
	for code := range tables {
		a, x0, y0 := initRand(0, code)
		b, x1, y1 := initRand(1, code)
		if code == 0 {
			x, y = pair(x0, x1), pair(y0, y1)
		}
		t := &tables[code]
		for i := range t.state {
			t.state[i] = pair(a.state[i+1], b.state[i+1])
		}
		for i := range t.prefix {
			t.prefix[i] = pair(a.step(), b.step())
		}
	}
	return
}

// selectRand 职责：根据初始负尾项选择仿射分支。使用：两类序列共用。边界：遇到非规范余数负一或模数时走原始循环。
// 逻辑流：首轮第 24 项减去负尾数、第 55 项用负尾数减第 31 项。二的三十二次方模 M 等于二，正溢出要减二，负溢出要加二。
func selectRand(seed uint32) *randTable {
	if seed <= 161803398 {
		return &randTables[0]
	}
	if seed > math.MaxInt32 {
		return nil
	}
	d := seed - 161803398
	x := uint32(first24.at(seed)) + d
	y := uint32(first31.at(seed)) + d
	if x-math.MaxInt32 <= 1 || y-(math.MaxInt32+1) <= 1 {
		return nil
	}
	code := x>>31 | (y>>31)<<1
	return &randTables[code]
}

// newRand 职责：初始化完整可变随机流。使用：用于地形洗牌和坐标游走。边界：特殊余数和最小负数复用旧算法。
func newRand(seed int32) DotNet35Random {
	if seed < 0 {
		seed = -seed
	}
	t := selectRand(uint32(seed))
	if t == nil {
		r, _, _ := initRand(seed, 0)
		return r
	}
	var r DotNet35Random
	r.j = 31
	for i := range t.state {
		r.state[i+1] = t.state[i].at(uint32(seed))
	}
	return r
}

// shortRand 职责：保存短序列的选表结果。使用：按零基下标直接读取。边界：同一条流最多使用二百五十六项。
type shortRand struct {
	table *randTable
	key   uint32
	pos   int
}

// short 职责：选择前缀系数表。使用：独立子种子的固定抽样。边界：不会初始化整个随机环。
func short(seed int32) shortRand {
	if seed < 0 {
		seed = -seed
	}
	t := selectRand(uint32(seed))
	if t == nil {
		t = exceptionPrefix(seed)
	}
	return shortRand{table: t, key: uint32(seed)}
}

// exceptionTables 职责：保存两条首轮判别式各两种非规范值和最小负数的常数前缀。使用：极少数种子按需构造。边界：表中斜率为零，互不共享游标。
var exceptionTables [5]struct {
	once  sync.Once
	table randTable
}

// exceptionPrefix 职责：用原始循环计算特殊前缀。使用：仅 selectRand 无法给出标准余数时进入。边界：两条判别式的斜率加一均非零，模素数下每个例外等式至多对应一个正种子。
func exceptionPrefix(seed int32) *randTable {
	slot := uint32(4)
	if seed >= 0 {
		k := uint32(seed)
		d := k - 161803398
		x := uint32(first24.at(k)) + d - math.MaxInt32
		if x <= 1 {
			slot = x
		} else {
			slot = 2 + (uint32(first31.at(k)) + d - (math.MaxInt32 + 1))
		}
	}
	e := &exceptionTables[slot]
	e.once.Do(func() {
		q, _, _ := initRand(seed, 0)
		for i := range e.table.prefix {
			e.table.prefix[i].base = uint32(q.step())
		}
	})
	return &e.table
}

// at 职责：直取零基第几项。使用：跳过无需计算的字段。边界：保留乘倒数的舍入。
func (r shortRand) at(i int) float64 {
	return float64(r.table.prefix[i].at(r.key)) * (1. / math.MaxInt32)
}

// next 职责：顺序读取前缀。使用：用于可变分支。边界：只推进当前游标。
func (r *shortRand) next() float64 { i := r.pos; r.pos++; return r.at(i) }

// seed 职责：保留原子种子截断方式。使用：短流分派。边界：不能直接用环的原始整数。
func (r *shortRand) seed() int32 { return int32(r.next() * math.MaxInt32) }

// n 职责：生成离散抽样。使用：短序列业务分支。边界：唯一选项不消耗抽样。
func (r *shortRand) n(n int) int {
	if n <= 1 {
		return 0
	}
	return int(r.next() * float64(n))
}

// f32 职责：截断单位样本。使用：生成气体和星型参数。边界：先求双精度值。
func (r *shortRand) f32() float32 { return float32(r.next()) }
