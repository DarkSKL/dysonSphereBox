package planet

// 文件职责：按原版电杆吸附网格记录单次寻路的落点。
// 使用：电网搜索逐个考察步幅与方向时调用。
// 边界：只共享不随工地变化的网格与角度，障碍、设备和路径状态均不跨次复用。

import (
	"math"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
)

// wireDirections 职责：保存绕行角度的正余弦；使用：按原登记顺序展开每种步幅；边界：仍先乘步幅再缩放切向量。
var wireDirections = func() []struct{ sin, cos float64 } {
	angles := [...]float64{0, -.3, .3, -.65, .65, -1, 1, -1.57, 1.57, -2.25, 2.25, math.Pi}
	out := make([]struct{ sin, cos float64 }, len(angles))
	for i, angle := range angles {
		out[i].sin, out[i].cos = math.Sincos(angle)
	}
	return out
}()

// wireLastRow 职责：限定地表杆位的纬格；使用：南北对称索引；边界：排除两极。
const wireLastRow = 249

// wireLatitudeStep 职责：保存原版单精度纬格；使用：反查和吸附共享同一步长；边界：只用于原版半径。
var wireLatitudeStep, _ = geometry.LatitudeStep32(geometry.Vanilla200)

// wireRow 职责：保存一条纬线的粘贴格距与最远经格；使用：将带符号的经格映射到位图；边界：接缝两侧分别保留。
type wireRow struct {
	step       float64
	lastColumn int
}

// wireRows 职责：预先按单精度纬度计算各行格距；使用：替代逐候选调用相同的几何查询；边界：只使用原版粘贴算法。
var wireRows = func() [2*wireLastRow + 1]wireRow {
	var rows [2*wireLastRow + 1]wireRow
	for i := range rows {
		lat := float32(i-wireLastRow) * float32(wireLatitudeStep)
		step, _ := geometry.PasteLongitudeStep32(geometry.Radians(lat), geometry.Vanilla200)
		rows[i] = wireRow{step: float64(step), lastColumn: int(math.Round(math.Pi / float64(step)))}
	}
	return rows
}()

// snapWirePoint 职责：返回吸附后的位置和有符号格号；使用：先据格号查重，再用原位置核验；边界：保留负零、单精度纬格乘法及接缝经度。
func snapWirePoint(point placement.Vector) (Position, int, int) {
	unit := unitVector(point)
	row := min(wireLastRow, max(-wireLastRow, math.Round(math.Asin(unit[1])/float64(wireLatitudeStep))))
	if math.IsNaN(row) {
		return Position{Latitude: row}, wireLastRow + 1, 0
	}
	step := wireRows[int(row)+wireLastRow].step
	column := math.Round(math.Atan2(unit[0], -unit[2]) / step)
	p := Position{Latitude: float64(float32(row) * float32(wireLatitudeStep)), Longitude: column * step}
	return p, int(row), int(column)
}

// wireVisits 职责：逐行按需分配访问位图；使用：每次寻路独立创建；边界：只登记已入队或确实受阻的格点，父链间距失败允许换路重试。
type wireVisits [len(wireRows)][]uint64

// cell 职责：定位格点所在的字与掩码；使用：调用方核验后置位；边界：非网格坐标不占用有效格点。
func (seen *wireVisits) cell(row, column int) (*uint64, uint64) {
	i := row + wireLastRow
	if uint(i) >= uint(len(seen)) {
		return nil, 0
	}
	last := wireRows[i].lastColumn
	if column < -last || column > last {
		return nil, 0
	}
	if seen[i] == nil {
		seen[i] = make([]uint64, (2*last)/64+1)
	}
	j := column + last
	return &seen[i][j/64], uint64(1) << (j % 64)
}

// recordStart 职责：登记精确位于搜索网格上的已有节点；使用：起点入队后调用；边界：高层、偏格和跨接缝的起点不能遮蔽附近的地表落点。
func (seen *wireVisits) recordStart(p Position) {
	row := math.Round(p.Latitude / float64(wireLatitudeStep))
	if p.Height != 0 || math.Abs(row) > wireLastRow || p.Latitude != float64(float32(row)*float32(wireLatitudeStep)) {
		return
	}
	step := wireRows[int(row)+wireLastRow].step
	column := math.Round(p.Longitude / step)
	if p.Longitude != column*step {
		return
	}
	if word, bit := seen.cell(int(row), int(column)); word != nil {
		*word |= bit
	}
}
