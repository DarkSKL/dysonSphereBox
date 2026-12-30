package build

// 文件职责：构建与运输容量分组解耦的双排机器街道原型，保留独立低轨、真实采样和逐组容量。
// 使用：密铺适配器在全场接线前调用；边界：喷涂和监测作为独立附件保留；外围接驳和供电完成前不能作为整厂结果。

import (
	"context"
	"math"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

// denseStreetFoldClearanceKey 职责：携带完整候选的真实折排间隙；使用：密芯供电无解后试探必要净空；边界：仅增加实体间距，不改变原型或供电规则。
type denseStreetFoldClearanceKey struct{}

// denseStreetPort 职责：公开容量段的真实低轨端口；使用：调用方创建分数坐标到全场网格的实体接驳；边界：不能用坐标标记代替连续带。
type denseStreetPort struct {
	// group/item/input 职责：标识原始容量组与物料方向；使用：绑定规范物料图；边界：组下标保持调用方counts顺序。
	group, item int
	input       bool
	// head/inner 职责：保存端口与相邻内侧带节点；使用：移动后确定向外方向；边界：两者始终属于同一物料链。
	head, inner *placed
	// requiredRate/capacity 职责：记录该组满负荷需求及所选带容量；使用：接驳能力检查；边界：不假定货物堆叠或额外科技。
	requiredRate, capacity materialRate
}

// outward 职责：按当前实体位置给出端口向外方向；使用：平移旋转后的接驳；边界：仅为单位水平方向，不生成带。
func (port denseStreetPort) outward() vector {
	delta := vector{port.head.a.x - port.inner.a.x, port.head.a.y - port.inner.a.y, 0}
	length := math.Hypot(delta.x, delta.y)
	if length == 0 {
		return vector{}
	}
	return vector{delta.x / length, delta.y / length, 0}
}

// denseStreetSeam 职责：保存相邻容量段的实际接续证据；使用：诊断必要间距和折排信息；边界：数值是有界候选中首个通过值，不声称数学最小值。
type denseStreetSeam struct {
	// group 职责：定位本接续段；使用：回连原始counts；边界：不是空间排序号。
	group int
	// gap 职责：记录已验证的机器额外间距。使用：密铺接续检查。边界：传送带的相位已写入实际几何。
	gap float64
	// rotated 职责：标识奇数组为填满两排使用了180度刚性旋转；使用：端口方向解释；边界：不交换物料。
	rotated bool
	// street/baseY 职责：记录折排街道及其实际小数基线；使用：复现紧凑矩形；边界：不是固定区块高度。
	street int
	baseY  float64
}

// denseStreet 职责：保存已通过局部几何和采样检查的街道；使用：适配器接入阶段；边界：未接全场运输或供电。
type denseStreet struct {
	// groups 职责：保存各容量组的实际产线；使用：连同all接入transportRow与机器终检登记；边界：按输入counts下标返回，不能只接管实体而丢掉产线元数据。
	groups []*line
	// all 职责：保存机器、臂及必要低轨；使用：整体落位和最终编号；边界：不包含已裁掉的地面坡道。
	all []*placed
	// ports 职责：保存所有独立物料端口；使用：后续连续接驳；边界：不能合并不同容量组的节点身份。
	ports []denseStreetPort
	// seams 职责：保存各组接续的几何选择；使用：审阅间距；边界：不代表游戏实测。
	seams []denseStreetSeam
	// beltNodesBefore/beltNodesAfter 职责：统计原低轨单元与街道核心的带数；使用：解释移除地面长头的收益；边界：后续外围接驳尚未计入after。
	beltNodesBefore, beltNodesAfter int
	// streetCount 职责：记录折排后的双排街道数；使用：防止只用长条换取密度；边界：各容量段依旧独立。
	streetCount int
	// checks 职责：保留被选中参考装配的真实局部间距证据；使用：scratch接管时转移诊断；边界：不复用试探过程的cargo成功日志。
	checks []LogisticsCheck
	// accessories 职责：保存各容量组拆出的喷涂和监测模块；使用：组装完整街道；边界：附件不计入核心实体集合。
	accessories []*denseStreetAccessory
}

// selectDenseStreet 职责：比较双排矩形核心；使用：构建带独立附件的街道；边界：保留原容量分组、候选顺序及完整终检。
func (b *builder) selectDenseStreet(ctx context.Context, p productionLine, r quant.Recipe, counts []int) (*denseStreet, error) {
	limits := []int{1, 2, 3, len(counts)}
	adaptive := true
	if b.denseStreetGroupLimit != 0 {
		adaptive = false
		limit := b.denseStreetGroupLimit
		if limit < 0 {
			limit = len(counts)
		}
		limits = []int{min(len(counts), limit)}
	}
	seen := map[int]bool{}
	var best *denseStreet
	bestScore := math.Inf(1)
	var lastError error
	for next := 0; next < len(limits); next++ {
		limit := limits[next]
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if limit < 1 || limit > len(counts) || seen[limit] {
			continue
		}
		seen[limit] = true
		candidate, err := b.memoDenseStreet(ctx, p, r, counts, limit)
		if err != nil {
			lastError = err
			continue
		}
		low, high := bounds(candidate.all)
		width, height := high.x-low.x, high.y-low.y
		if width <= 0 || height <= 0 {
			continue
		}
		if adaptive && limit == 1 {
			// 从实际单段折排的长宽估计接近正方形的组数；只增加最多三个邻近整数候选。
			ideal := int(math.Round(math.Sqrt(height / width)))
			for _, extra := range []int{ideal - 1, ideal, ideal + 1} {
				if extra > 0 && extra <= len(counts) {
					limits = append(limits, extra)
				}
			}
		}
		aspect := math.Max(width, height) / math.Min(width, height)
		score := layoutShapeCost(b.policy.shape.PreferredAspect, width*height, aspect)
		if best == nil || score < bestScore {
			best, bestScore = candidate, score
		}
	}
	if best != nil {
		return best, nil
	}
	if lastError != nil {
		return nil, lastError
	}
	return nil, &blueprint.Error{Code: "GEN_E_DENSITY_STREET_SCOPE", Message: "街道原型需要至少两个有效容量组"}
}
