package build_test

// 文件职责是验证同图升档与省料的组合。使用真实钢材配方回放普通、节省和锁定请求。
// 验证边界为已编码的型号、连接、额定用电和外部供需，运行吞吐仍需在游戏中检查。

import (
	"math/big"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/utils/exact"
)

// TestTransportUpgradeAndSavings 的职责是防止省料覆盖已升档的瓶颈爪。
// 使用密铺配送模式每分钟生产 60 钢材。比较边界为同一份量化计划，不依赖固定建筑编号或生成耗时。
func TestTransportUpgradeAndSavings(t *testing.T) {
	reserveWorkflow(t, "")
	req, _ := materialRequest(t, 1103, 63, 2, 60, []int{1101}, true)
	req.Setting.BeltLv, req.Setting.InserterLv = 2, 2
	catalog, err := facts.Load()
	if err != nil {
		t.Fatal(err)
	}

	// check 的职责是使用严格解码的原型逐件复算档位和功率。边界仅限本例无喷涂、无额外功率倍率的配置。
	check := func(name string, result build.Result, doc blueprint.Document, want [7]int) {
		t.Helper()
		var got [7]int
		var work, idle int64
		for _, b := range doc.Buildings {
			f, ok := catalog.Lookup(int(b.ItemID))
			if !ok || !f.PowerKnown || f.ModelIndex != int(b.ModelIndex) {
				t.Fatalf("%s 设备 %d 模型 %d 与原型不符或缺少用电数据", name, b.ItemID, b.ModelIndex)
			}
			if f.Power != nil {
				work += f.Power.Work
				idle += f.Power.Idle
			}
			switch {
			case b.ItemID >= 2001 && b.ItemID <= 2003:
				got[b.ItemID-2001]++
			case b.ItemID >= 2011 && b.ItemID <= 2014:
				got[3+b.ItemID-2011]++
			}
		}
		if got != want {
			t.Fatalf("%s 各档传送带与分拣器件数 %v，预期 %v", name, got, want)
		}
		power := result.Statistics.Power
		rated, err := exact.ParseRationalWithFloat(power.ConfiguredWorkMWExact, power.ConfiguredWorkMW)
		if err != nil || rated.Cmp(big.NewRat(work*60, 1_000_000)) != 0 {
			t.Fatalf("%s 配置功率 %v MW 与实物每个逻辑帧 %d 焦耳不符，错误 %v", name, rated, work, err)
		}
		standby, err := exact.ParseRationalWithFloat(power.IdleMWExact, power.IdleMW)
		if err != nil || standby.Cmp(big.NewRat(idle*60, 1_000_000)) != 0 {
			t.Fatalf("%s 待机功率 %v MW 与实物每个逻辑帧 %d 焦耳不符，错误 %v", name, standby, idle, err)
		}
	}
	normal, base := reserveGenerate(t, req, 0)
	check("默认", normal, base, [7]int{0, 38, 0, 0, 7, 1, 0})
	req.Setting.EconomizeTransport = true
	saving, reduced := reserveGenerate(t, req, 4)
	check("省料", saving, reduced, [7]int{20, 18, 0, 3, 4, 1, 0})
	req.Setting.LockTransportLevels = true
	locked, fixed := reserveGenerate(t, req, 3)
	check("同时锁档和省料", locked, fixed, [7]int{0, 38, 0, 0, 8, 0, 0})

	// position 的职责是提供本例每个实体的唯一空间键。使用同一区域两端坐标，边界不含可变的型号和索引。
	type position struct {
		area          int8
		first, second blueprint.Point
	}
	origins := make(map[position]int32, len(base.Buildings))
	for _, b := range base.Buildings {
		origins[position{b.AreaIndex, b.LocalOffset, b.LocalOffset2}] = b.Index
	}
	if len(origins) != len(base.Buildings) {
		t.Fatal("原图存在重合实体，无法按位置比较")
	}

	// compare 的职责是使用两端位置匹配实物并归一化连接编号。边界只允许带爪替换原型，不能变更朝向、参数或外口。
	compare := func(name string, result build.Result, doc blueprint.Document, lock bool) {
		t.Helper()
		if len(doc.Buildings) != len(base.Buildings) || !reflect.DeepEqual(doc.Areas, base.Areas) {
			t.Fatalf("%s 改动了区域或建筑总数", name)
		}
		mapping := map[int32]int32{-1: -1}
		seen := make(map[int32]bool, len(origins))
		for _, b := range doc.Buildings {
			i, ok := origins[position{b.AreaIndex, b.LocalOffset, b.LocalOffset2}]
			if !ok || seen[i] {
				t.Fatalf("%s 无法唯一匹配建筑 %d", name, b.Index)
			}
			seen[i], mapping[b.Index] = true, i
		}
		// remap 的职责是把本图接线映射回默认图。使用负一保留空引用，拒绝边界外的悬空索引。
		remap := func(i int32) int32 {
			t.Helper()
			j, ok := mapping[i]
			if !ok {
				t.Fatalf("%s 找不到原建筑 %d", name, i)
			}
			return j
		}
		for _, b := range doc.Buildings {
			b.Index, b.InputObjIdx, b.OutputObjIdx = remap(b.Index), remap(b.InputObjIdx), remap(b.OutputObjIdx)
			prior := base.Buildings[b.Index]
			if b.ItemID != prior.ItemID {
				allowed := prior.ItemID == 2012 && b.ItemID == 2011 || prior.ItemID == 2002 && b.ItemID == 2001
				if lock {
					allowed = prior.ItemID == 2013 && b.ItemID == 2012
				}
				if !allowed {
					t.Fatalf("%s 设备 %d 不应替换为 %d", name, prior.ItemID, b.ItemID)
				}
				b.ItemID, b.ModelIndex = prior.ItemID, prior.ModelIndex
			}
			if !reflect.DeepEqual(prior, b) {
				t.Fatalf("%s 建筑 %d 的接线、位置或参数变化", name, b.Index)
			}
		}
		ports := append([]build.BoundaryPort(nil), result.LogisticsSummary.ExternalPorts...)
		for j := range ports {
			ports[j].BuildingIndex = int(remap(int32(ports[j].BuildingIndex)))
		}
		if !reflect.DeepEqual(ports, normal.LogisticsSummary.ExternalPorts) {
			t.Fatalf("%s 外部供料或出货变化", name)
		}
	}
	compare("省料", saving, reduced, false)
	compare("同时锁档和省料", locked, fixed, true)
}
