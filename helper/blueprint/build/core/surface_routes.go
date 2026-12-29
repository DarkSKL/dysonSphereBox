package build

// 文件职责：把最终 Area 局部坐标映射到球面并校验已知的带接线距离限制。
// 使用：球面结果编码前，对最终 float32 建筑记录运行。
// 边界：目前针对原版半径 200、未旋转的建议锚点；不模拟科技、地形或分拣器端口修正。

import (
	"context"
	"fmt"
	"math"

	"DysonSphereBox/helper/blueprint"
)

// surfaceAreaOrigin 职责：保存原生区域的经纬弧度；使用：最终坐标映射；边界：使用游戏 float32 运算。
type surfaceAreaOrigin struct{ longitude, latitude float32 }

// surfaceWorldPositionsFor 职责：复现指定端点的建议锚点坐标；使用：第一、第二端点共用映射；边界：未知主网格拒绝，不修改记录或浮点计算顺序。
// 逻辑流：解析区域父链，按实体首次引用构建区域框架，再按原记录顺序逐点投影。
func (encoding *surfaceEncoding) surfaceWorldPositionsFor(records []blueprint.Building, secondary bool) ([]vector, error) {
	return encoding.projectRecordPositions(records, secondary, nil, nil)
}

// projectRecordPositions 职责：对同一锚点和记录重算球面点。使用：范围复核可传独占目的切片，同点双端复用当前第一端。边界：上一纬度的任何点都不得保留。
func (encoding *surfaceEncoding) projectRecordPositions(records []blueprint.Building, secondary bool, positions, first []vector) ([]vector, error) {
	var scope pasteProjection
	var local [4]pasteAreaFrame
	if err := scope.init(encoding, local[:]); err != nil {
		return nil, err
	}
	if cap(positions) < len(records) {
		positions = make([]vector, len(records))
	} else {
		positions = positions[:len(records)]
	}
	for i := range records {
		r := &records[i]
		offset := r.LocalOffset
		if secondary {
			if len(first) == len(records) && r.LocalOffset == r.LocalOffset2 {
				positions[i] = first[i]
				continue
			}
			offset = r.LocalOffset2
		}
		pos, err := scope.at(r.AreaIndex, offset)
		if err != nil {
			return nil, err
		}
		positions[i] = pos
	}
	return positions, nil
}

// validateBeltDistancesContext 职责：检查球面带接线距离并响应生成取消；使用：候选锚点预检；边界：只验证已知距离，不能替代路线或端口碰撞规则。
func (encoding *surfaceEncoding) validateBeltDistancesContext(ctx context.Context, records []blueprint.Building) error {
	return encoding.validateBeltConnections(ctx, records, false)
}

// validateBeltConnections 职责：逐边检查实物距离和可选的科技坡度限制。使用：成图验收与连续纬格验证。
// 边界：每条带带边只按出货方向读取一次，不把分拣器和连接塔身的距离算作坡度。
func (encoding *surfaceEncoding) validateBeltConnections(ctx context.Context, records []blueprint.Building, limited bool) error {
	done := ctx.Done()
	if generationCancelled(done) {
		return &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "传送带距离检查已取消或超时"}
	}
	positions, err := encoding.surfaceWorldPositions(records)
	if err != nil {
		return err
	}
	links := encoding.recordLinks(records)
	for i := range records {
		record := &records[i]
		if generationCancelled(done) {
			return &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "传送带距离检查已取消或超时"}
		}
		if !surfaceIsBelt(record.ItemID) {
			continue
		}
		for _, connection := range []struct {
			index  int32
			output bool
		}{{record.OutputObjIdx, true}, {record.InputObjIdx, false}} {
			if connection.index < 0 {
				continue
			}
			j, exists := links.Lookup(connection.index)
			if !exists {
				return &blueprint.Error{Code: "GEN_E_SURFACE_ROUTING", Message: "传送带连接指向蓝图外部"}
			}
			otherBelt := surfaceIsBelt(records[j].ItemID)
			if otherBelt && !connection.output {
				continue
			}
			// 游戏构建 25955035 的 CheckBuildConditions 直接用 sqrMagnitude
			// 与 5.3/16/28 比较；这些已经是平方阈值，不可再次平方放宽。
			limit := float32(16)
			if otherBelt {
				if limited && !surfaceGradeOK(positions[i], positions[j], encoding.planar) {
					return &blueprint.Error{Code: "GEN_E_SURFACE_ROUTING", Message: fmt.Sprintf("当前限制传送带坡度，带节 %d 到 %d 的线路过陡。请放宽布局空间或调整排长后重试", record.Index, records[j].Index)}
				}
				limit = 5.3
			} else if records[j].ItemID == 2307 {
				limit = 28
			}
			x := float32(positions[i].x) - float32(positions[j].x)
			y := float32(positions[i].y) - float32(positions[j].y)
			z := float32(positions[i].z) - float32(positions[j].z)
			if x*x+y*y+z*z > limit {
				return &blueprint.Error{Code: "GEN_E_SURFACE_ROUTING", Message: fmt.Sprintf("传送带 %d(物品%d,局部%.2f,%.2f,%.2f) 与建筑 %d(物品%d,局部%.2f,%.2f,%.2f) 在纬带 %d 的距离 %.3f 超出 %.3f 接线限制", record.Index, record.ItemID, record.LocalOffset.X, record.LocalOffset.Y, record.LocalOffset.Z, records[j].Index, records[j].ItemID, records[j].LocalOffset.X, records[j].LocalOffset.Y, records[j].LocalOffset.Z, record.AreaIndex, math.Sqrt(float64(x*x+y*y+z*z)), math.Sqrt(float64(limit)))}
			}
		}
	}
	return nil
}

// surfaceIsBelt 职责：识别已知原版传送带原型；使用：距离规则选择；边界：未适配 Mod 原型不自行归类。
func surfaceIsBelt(item int16) bool { return item >= 2001 && item <= 2003 }
