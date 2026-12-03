package build

// 文件职责：验证小型塔厂的有限轮廓摆位能跨过塔中心净距。
// 使用：装箱回归；边界：用独立塔和生产单元测试选择格位，最终建造规则由工作流回放核验。

import (
	"context"
	"math"
	"testing"
)

// TestSmallPackingFindsStationClearance 职责：验证外框边缘以外仍会尝试合法塔位；使用：小型刚体装箱回归；边界：搜索不得突破纬向预算或缩小塔间距。
func TestSmallPackingFindsStationClearance(t *testing.T) {
	const height, gap = 10, 24
	tower := neighborFrame{width: 7, height: 7, towers: []vector{{x: 3, y: 3}}}
	machine := neighborFrame{width: 4, height: 3}
	blocks := []neighborBlock{
		{frames: [4]neighborFrame{tower, tower, tower, tower}},
		{frames: [4]neighborFrame{tower, tower, tower, tower}},
		{frames: [4]neighborFrame{machine, machine, machine, machine}},
	}
	shape := DefaultLayoutShapePolicy()
	b := &builder{policy: &assemblyPolicy{shape: &shape}}
	poses, _, err := b.packSmallUnits(context.Background(), blocks, height, gap)
	if err != nil {
		t.Fatal(err)
	}
	if len(poses) != len(blocks) {
		t.Fatalf("应摆下两座塔和生产单元，得到 %d 个落点", len(poses))
	}
	if distance := math.Hypot(float64(poses[0].x-poses[1].x), float64(poses[0].y-poses[1].y)); distance != gap {
		t.Fatalf("应选中满足净距的最邻近格位，实际塔距 %.3f 格", distance)
	}
	for i, pose := range poses {
		if pose.y < 0 || pose.y+blocks[i].frames[pose.turn].height > height {
			t.Fatalf("第 %d 个单元超出纬向预算", i)
		}
	}
}
