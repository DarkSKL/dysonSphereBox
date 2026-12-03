package main

// 文件职责：验证混合抽样的覆盖约束。使用：回归工具测试。边界：只检查生成前的输入，真实蓝图由整批运行验收。

import (
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// TestMixedSampleCoverage 职责：防止配对重复或遗漏公开纬区。使用：修改抽样器时核对模式配额、可重放性和所有扩展开关。边界：单个样本的可行性不参与筛选。
func TestMixedSampleCoverage(t *testing.T) {
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	const seed = 20261203
	cases := drawMixedCases(seed, data)
	if len(cases) != 60 || !reflect.DeepEqual(cases, drawMixedCases(seed, data)) {
		t.Fatal("相同种子必须重放相同的六十组输入")
	}
	products, zones := map[int]bool{}, map[string]bool{}
	modes, densities := map[int]int{}, map[string]int{}
	var powered, buffered, monitored, suppliedWarpers int
	effects := map[int]bool{}
	for i, c := range cases {
		id := c.Quant.Targets[0].ItemID
		if c.ID != i+1 || products[id] || c.Seed != seed {
			t.Fatalf("用例 %d 的编号、种子或目标重复：%d", i+1, id)
		}
		products[id] = true
		modes[c.Mode]++
		densities[c.Density]++
		if c.Density == "dense" {
			zones[c.Surface.LatitudeZone] = true
		}
		if *c.Setting.NeedPower {
			powered++
		}
		if c.Setting.EnableIntermediateBuffer {
			buffered++
		}
		if c.Setting.EnableFlowMonitor {
			monitored++
		}
		if c.Setting.RequestStationWarpers {
			if c.Mode != 4 {
				t.Fatal("非星际塔不能请求补充翘曲器")
			}
			suppliedWarpers++
		}
		for _, config := range c.Quant.Scheme.SchemeForRecipe {
			effects[config.ProductionMode] = true
		}
	}
	for mode := 1; mode <= 4; mode++ {
		if modes[mode] != 15 {
			t.Errorf("模式 %d 共有 %d 组", mode, modes[mode])
		}
	}
	for _, option := range build.DensityLatitudeOptions() {
		if !zones[option.Value] {
			t.Errorf("未抽到建造位置 %s", option.Value)
		}
	}
	if densities["dense"] != 30 || densities["standard"] != 30 || !effects[0] || !effects[1] || !effects[2] {
		t.Fatal("密度或配方喷涂覆盖不足")
	}
	for _, count := range []int{powered, buffered, monitored, suppliedWarpers} {
		if count <= 0 || count >= len(cases) {
			t.Fatal("扩展开关没有同时覆盖开启与关闭")
		}
	}
}
