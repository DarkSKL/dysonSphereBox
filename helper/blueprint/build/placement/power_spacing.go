package placement

// 文件职责：提供原版电力节点之间的建造间距。使用：工区选址与蓝图终检共用；边界：节点供电范围和静态建造盒另查。

// HasPowerNodeSpacing 标识参与整图电力间距检查的原型。蓄电器也会被其他节点检查。
func HasPowerNodeSpacing(item int16) bool {
	return item >= 2201 && item <= 2213
}

// PowerNodeSpacingSquared 返回两个电力节点的最小距离平方，供球面落位与终检比较。恰好等于阈值允许。
func PowerNodeSpacingSquared(left, right int16) float32 {
	switch {
	case (left == 2206 || left == 2207) && (right == 2206 || right == 2207):
		return 0
	case left == 2203 && right == 2203:
		return 110.25
	case left == 2213 && right == 2213:
		return 144
	default:
		return 12.25
	}
}
