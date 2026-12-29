package conveyor

// 文件职责：验证通道估价不受坐标原点、带头先后次序影响。
// 使用：用可直接手算的单通道、复用和交叉构造验证。边界：最终可通行性由实物寻路与独立校验决定。

import (
	"math"
	"testing"
)

// TestConveyorCorridorTangents 职责：检验两端切线和紧邻两转的代价。使用：沿直线、迎头和反向三种姿态。边界：共置端和垂直接口也必须有有限代价。
func TestConveyorCorridorTangents(t *testing.T) {
	var board Board
	p, q := Port{X: -2, DX: 1}, Port{X: 3, DX: -1}
	line := Link{Moving: p, Fixed: q}
	if x := board.Score(line, 0, 0); x != 5 {
		t.Fatalf("直线成本 %g", x)
	}
	back := line
	back.Moving.DX = -1
	if x := board.Score(back, 0, 0); x != 9 {
		t.Fatalf("逆向出线成本 %g", x)
	}
	if x := board.Score(line, 5, 0); x < 0 || math.IsNaN(x) || math.IsInf(x, 0) {
		t.Fatalf("共置接口成本 %g", x)
	}
	if x, y := board.Score(line, 0, 1), board.Score(line, 0, 3); x-6 <= y-8 {
		t.Fatalf("连续短折与分散折成本 %g / %g", x, y)
	}
	for a := -1.; a <= 1; a++ {
		for b := -1.; b <= 1; b++ {
			if a != 0 && b != 0 {
				continue
			}
			for dx := -3.; dx <= 4; dx += .5 {
				l := Link{Moving: Port{X: dx, Y: 3, Z: 1, DX: a, DY: b}, Fixed: q, Weight: 1.25}
				if board.Score(l, 0, 0) != board.Score(Link{Moving: q, Fixed: l.Moving, Weight: l.Weight}, 0, 0) {
					t.Fatalf("首尾互换改变成本 %+v", l)
				}
			}
		}
	}
}

// TestConveyorBoardIsolation 职责：检查已闭合的通道和重置。使用：同线重叠、内交、端点相接。边界：不得将前一个姿态的占用带给下一个姿态。
func TestConveyorBoardIsolation(t *testing.T) {
	var board Board
	a := Link{Moving: Port{X: -3}, Fixed: Port{X: 2}}
	b := Link{Moving: Port{Y: -2}, Fixed: Port{Y: 3}}
	c := Link{Moving: Port{X: 2}, Fixed: Port{X: 4}}
	board.Reserve(a)
	if board.Score(a, 0, 0) != 10 || board.Score(b, 0, 0) != 6 || board.Score(c, 0, 0) != 2 {
		t.Fatal("通道接触或交叉收费错误")
	}
	board.Reset()
	if board.Score(a, 0, 0) != 5 || board.Score(b, 0, 0) != 5 {
		t.Fatal("姿态重置后残留占用")
	}
}
