package planet

import (
	"math"
	"testing"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

func TestGroundEnemyRotatedBoxAndRoute(t *testing.T) {
	halfDiagonal := math.Sqrt(.5)
	center := placement.Vector{-16, 0, -16}
	box := placement.Box{Center: center, HalfSize: placement.Vector{10, .25, .25},
		Axes: [3]placement.Vector{{halfDiagonal, 0, halfDiagonal}, {0, 1, 0}, {-halfDiagonal, 0, halfDiagonal}}}
	var idx obstacleIndex
	idx.enemyBoxes.add(&box)
	point := func(v placement.Vector) geometry.WorldPoint {
		return geometry.WorldPoint{X: geometry.WorldLength(v[0]), Y: geometry.WorldLength(v[1]), Z: geometry.WorldLength(v[2])}
	}
	inside := point(center.Add(box.Axes[0].Scale(8)))
	adjacent := point(center.Add(box.Axes[2].Scale(.8)))
	if !idx.enemyBoxes.spanConflict(inside, inside, .45) || idx.enemyBoxes.spanConflict(adjacent, adjacent, .45) {
		t.Fatal("转动长盒端点或相邻净空核验异常")
	}
	// 两端均在盒外，线段跨负三维桶边界并穿过旋转盒。
	first, last := point(center.Add(placement.Vector{-15, 0, 0})), point(center.Add(placement.Vector{15, 0, 0}))
	if idx.enemyBoxes.spanConflict(first, first, .45) || idx.enemyBoxes.spanConflict(last, last, .45) || !idx.enemyBoxes.spanConflict(first, last, .45) {
		t.Fatal("跨桶线段需检测中部相交，两端应保持净空")
	}
}

func TestGroundEnemyVerifiedModelAndPose(t *testing.T) {
	q := math.Sqrt(.5)
	enemy := saveanalysis.GroundEnemy{ProtoID: 8124, ModelIndex: 296, Position: galaxy.Vector{X: -16, Z: -200}, Rotation: [4]float64{0, 0, q, q}}
	boxes := savedEnemyBoxes(enemy)
	if len(boxes) != 1 || boxes[0].HalfSize != (placement.Vector{4.75, 4, 4.5}) ||
		boxes[0].Center.Sub(placement.Vector{-19.5, 0, -201.1}).Dot(boxes[0].Center.Sub(placement.Vector{-19.5, 0, -201.1})) > 1e-12 ||
		math.Abs(boxes[0].Axes[0][1]-1) > 1e-12 {
		t.Fatalf("没有按当前原型数值和原版四元数生成旋转盒：%v", boxes)
	}
	for _, model := range []int64{292, 300} {
		mismatch := enemy
		mismatch.ModelIndex = model
		if len(savedEnemyBoxes(mismatch)) != 0 {
			t.Fatalf("用模型%d的已知尺寸替了未核实配对", model)
		}
	}
	invalid := enemy
	invalid.Rotation = [4]float64{}
	if len(savedEnemyBoxes(invalid)) != 0 {
		t.Fatal("无有效姿态却生成了实物障碍")
	}
}

func TestGroundEnemyNativeRailLengthKeepsNearbyClear(t *testing.T) {
	for _, c := range []struct {
		id       int64
		position galaxy.Vector
		rotation [4]float64
		length   float32
		native   placement.Vector
	}{
		{32, galaxy.Vector{X: 115.921677, Y: -21.679926, Z: 162.025620}, [4]float64{.57857215, -.06140549, -.47977445, .65673441}, 12.357378960, placement.Vector{111.9931, -26.01128, 164.0211}},
		{36, galaxy.Vector{X: 128.388077, Y: -6.444673, Z: 153.737198}, [4]float64{.59991050, .67065549, .39173999, .19201148}, 7.413910866, placement.Vector{131.0851, -5.350877, 151.4413}},
	} {
		enemy := saveanalysis.GroundEnemy{ID: c.id, ProtoID: 8127, ModelIndex: 299, Position: c.position, Rotation: c.rotation, ConnectorLength: c.length}
		boxes := savedEnemyBoxes(enemy)
		if len(boxes) != 1 {
			t.Fatalf("未得到轨道 %d 的一个建造盒", c.id)
		}
		box := boxes[0]
		delta := box.Center.Sub(c.native)
		if box.HalfSize != (placement.Vector{.5, .25, float64((c.length - 1) / 2)}) || delta.Dot(delta) > 1e-8 {
			t.Fatalf("轨道 %d 的原版局部尺寸或已核实世界姿态不同：%+v", c.id, box)
		}
		var idx obstacleIndex
		idx.enemyBoxes.add(&box)
		point := func(p placement.Vector) geometry.WorldPoint {
			return geometry.WorldPoint{X: geometry.WorldLength(p[0]), Y: geometry.WorldLength(p[1]), Z: geometry.WorldLength(p[2])}
		}
		nearEnd := box.Center.Add(box.Axes[2].Scale(box.HalfSize[2] - .1))
		adjacent := point(nearEnd.Add(box.Axes[0].Scale(.8)))
		end := point(nearEnd)
		if !idx.enemyBoxes.spanConflict(end, end, .23) || idx.enemyBoxes.spanConflict(adjacent, adjacent, .23) {
			t.Fatalf("轨道 %d 的末端冲突或旁边净空不同", c.id)
		}
		enemy.ConnectorLength = 0
		unlinked := savedEnemyBoxes(enemy)
		if len(unlinked) != 1 || unlinked[0].HalfSize != (placement.Vector{.5, .25, 2.6}) {
			t.Fatalf("轨道 %d 在缺连接器情况下误用了动态长度：%v", c.id, unlinked)
		}
	}
}
