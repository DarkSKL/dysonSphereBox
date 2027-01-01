package build

// 文件职责：只加速单项规则对私有视图的原样检查；边界：对外摘要与冻结校验仍使用完整原指纹。

import (
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
)

// ruleRemainderFingerprint 职责：保留建筑数组以外的原摘要字段和规范编码；使用：冻结及单项私有核对。
func ruleRemainderFingerprint(document blueprint.Document, request Request, rules finalizationRuleContext) ([32]byte, error) {
	document.Buildings = nil
	return finalGeometryFingerprint(document, request, rules)
}

// sameRuleBuildings 职责：证明与入口已核验的建筑序列完全相同；边界：差异交原完整摘要决定。
func sameRuleBuildings(current, original []blueprint.Building) bool {
	if (current == nil) != (original == nil) || len(current) != len(original) {
		return false
	}
	for i := range current {
		if !sameRuleBuilding(&current[i], &original[i]) {
			return false
		}
	}
	return true
}

func sameRuleBuilding(a, b *blueprint.Building) bool {
	return a.Num == b.Num && a.RecordLayout == b.RecordLayout && a.Index == b.Index &&
		a.ItemID == b.ItemID && a.ModelIndex == b.ModelIndex && a.AreaIndex == b.AreaIndex &&
		sameRulePoint(a.LocalOffset, b.LocalOffset) && sameRulePoint(a.LocalOffset2, b.LocalOffset2) &&
		math.Float32bits(a.Yaw) == math.Float32bits(b.Yaw) && math.Float32bits(a.Tilt) == math.Float32bits(b.Tilt) &&
		math.Float32bits(a.Pitch) == math.Float32bits(b.Pitch) && math.Float32bits(a.Yaw2) == math.Float32bits(b.Yaw2) &&
		math.Float32bits(a.Tilt2) == math.Float32bits(b.Tilt2) && math.Float32bits(a.Pitch2) == math.Float32bits(b.Pitch2) &&
		a.OutputObjIdx == b.OutputObjIdx && a.InputObjIdx == b.InputObjIdx &&
		a.OutputToSlot == b.OutputToSlot && a.InputFromSlot == b.InputFromSlot &&
		a.OutputFromSlot == b.OutputFromSlot && a.InputToSlot == b.InputToSlot &&
		a.OutputOffset == b.OutputOffset && a.InputOffset == b.InputOffset &&
		a.RecipeID == b.RecipeID && a.FilterID == b.FilterID && a.Content == b.Content &&
		(a.Parameters == nil) == (b.Parameters == nil) && slices.Equal(a.Parameters, b.Parameters) &&
		(a.RawTail == nil) == (b.RawTail == nil) && slices.Equal(a.RawTail, b.RawTail)
}

func sameRulePoint(a, b blueprint.Point) bool {
	return math.Float32bits(a.X) == math.Float32bits(b.X) &&
		math.Float32bits(a.Y) == math.Float32bits(b.Y) &&
		math.Float32bits(a.Z) == math.Float32bits(b.Z)
}
