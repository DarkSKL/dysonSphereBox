package planet

import "DysonSphereBox/helper/blueprint/build/placement"

// groundEnemyBoxes 保存 0.10.35.29151 原版八种静态地面敌方设施 buildColliders 的数值。
// 使用：已本地化存档实体的严格原型与模型配对；边界：采纳已证实的建造盒，不使用战斗胶囊和模型渲染边界。
var groundEnemyBoxes = [...]enemyCollider{
	{center: placement.Vector{0, 5, -.8}, half: placement.Vector{6, 5, 5.75}},
	{center: placement.Vector{0, 4.2, -.6}, half: placement.Vector{4, 4.2, 3.75}},
	{center: placement.Vector{0, 3.2, -.8}, half: placement.Vector{3.5, 3.5, 3.65}},
	{center: placement.Vector{.6, 2.4, 0}, half: placement.Vector{2.9, 2.4, 3}},
	{center: placement.Vector{0, 3.5, -1.1}, half: placement.Vector{4.75, 4, 4.5}},
	{center: placement.Vector{0, 3, .2}, half: placement.Vector{1.9, 3, 1.9}},
	{center: placement.Vector{0, 3.7, -.3}, half: placement.Vector{1.65, 3.75, 1.5}},
	{center: placement.Vector{0, 0, 2.5}, half: placement.Vector{.5, .25, 2.6}},
}

func enemyColliderShapes(proto, model int64) []enemyCollider {
	i := model - 292
	if i < 0 || i >= int64(len(groundEnemyBoxes)) || proto != 8120+i {
		return nil
	}
	return groundEnemyBoxes[i : i+1]
}
