// 文件职责：构造分层随机原版产线。使用：回归工具按种子重放；边界：用例选择与生成结果无关。
package main

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

// caseInput 保存一次送入真实量化和生成入口的配置；编号按分层和随机顺序固定。
type caseInput struct {
	// Seed 和 ID 用于重放与跨版本配对。
	Seed uint64 `json:"seed"`
	ID   int    `json:"case"`
	// Family 和 Scale 在配对批次标记类型与规模，在混合批次标记主产物及外供方式。
	Family string `json:"family"`
	Scale  string `json:"scale"`
	// Mode 和 Density 保存本次实际请求的公开物流模式与布局密度。
	Mode    int    `json:"mode"`
	Density string `json:"density"`
	// Quant、Setting、Surface 是公开入口使用的输入，记录所有显式覆盖项。
	Quant   quant.Request       `json:"quant"`
	Setting build.Setting       `json:"setting"`
	Surface build.SurfaceLayout `json:"surface"`
}

// drawCases 职责：每类抽取小中大各一组。使用：整批或单例重放；边界：固定配额，不因失败替换。
func drawCases(seed uint64, dataset *quant.Dataset) []caseInput {
	families := []struct {
		name     string
		targets  []int
		maxRates [3]int
		external []int
	}{
		{"iron-copper", []int{1202, 1301}, [3]int{35, 160, 650}, nil},
		{"glass-prism", []int{1111, 1119}, [3]int{25, 125, 460}, nil},
		{"motor", []int{1203, 1204}, [3]int{20, 100, 260}, nil},
		{"silicon-processor", []int{1303, 1302}, [3]int{15, 64, 185}, nil},
		{"oil-coproduct", []int{1114, 1115}, [3]int{20, 77, 190}, nil},
		{"chemical-minerals", []int{1123, 1124}, [3]int{22, 82, 200}, []int{1116}},
		{"casimir", []int{1126}, [3]int{12, 44, 120}, []int{1118, 1123}},
		{"collider", []int{1127}, [3]int{6, 27, 72}, []int{1121, 1206}},
		{"matrix", []int{6001, 6002}, [3]int{22, 83, 190}, nil},
		{"advanced-chain", []int{1304, 1501, 1402}, [3]int{9, 36, 105}, []int{1126, 1117}},
	}
	rng := rand.New(rand.NewPCG(seed, 0x445350))
	cases := make([]caseInput, 0, 30)
	for scale, scaleName := range []string{"small", "medium", "large"} {
		for _, index := range rng.Perm(len(families)) {
			family := families[index]
			targets := slices.Clone(family.targets)
			rng.Shuffle(len(targets), func(i, j int) { targets[i], targets[j] = targets[j], targets[i] })
			req := quant.Request{Dataset: dataset.Info.Key}
			rates := family.maxRates[scale]
			count := 1
			if len(targets) > 1 && (index+scale)%3 == 0 {
				count = 2
			}
			for i, id := range targets[:count] {
				rate := (rates/2 + rng.IntN(rates-rates/2+1)) / (i + 1)
				req.Targets = append(req.Targets, quant.Target{ItemID: id, RatePerMinute: float64(rate)})
			}
			if len(family.external) != 0 && (scale != 2 || index == 7) {
				req.Settings.MineralizeList = make(map[string]bool, len(family.external))
				for _, id := range family.external {
					req.Settings.MineralizeList[dataset.ByID[id].Name] = true
				}
			}
			if (index+scale)%3 != 0 {
				req.Scheme.SchemeForRecipe = make([]quant.RecipeScheme, len(dataset.Recipes))
				for i, recipe := range dataset.Recipes {
					if kind, _ := quant.MachineKind(recipe.Factories[0]); kind > 0 && len(recipe.Factories) > 1 {
						req.Scheme.SchemeForRecipe[i].Building = rng.IntN(len(recipe.Factories))
					}
				}
			}
			power := (index+scale)%4 != 0
			setting := build.Setting{
				BeltLv: []int{1, 2, 3, 3, 3}[(index+scale)%5], InserterLv: 2 + rng.IntN(3),
				MaxMachineInALine: 8 + rng.IntN(11), MaxLays: 3 + rng.IntN(6), NeedPower: &power,
				StationInputPilerLevel: []int{1, 1, 1, 2, 4}[(index+2*scale)%5],
			}
			cases = append(cases, caseInput{Seed: seed, ID: len(cases) + 1, Family: family.name, Scale: scaleName,
				Mode: 3 + (index+scale)%2, Quant: req, Setting: setting})
		}
	}
	return cases
}

// withDensity 职责：套用对应的公开球面配置。使用：同组分别生成；边界：量化、运力和设备保持配对。
func (c caseInput) withDensity(density string) caseInput {
	c.Density = density
	c.Surface = build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, ExpandAdjacent: true}
	if density == "dense" {
		c.Surface.Mode = "explicitTropic"
		c.Surface.LatitudeZone = "equator"
	}
	return c
}

// name 职责：为生成结果标记可复现用例。使用：蓝图名称；边界：不参与随机输入。
func (c caseInput) name() string {
	return fmt.Sprintf("workflow-regression-%02d-%s-%s", c.ID, c.Family, c.Density)
}
