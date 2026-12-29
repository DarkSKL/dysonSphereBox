package build_test

// 文件职责：用真实量化请求核对运输精修的基线回退、最终实体、统计和两代预览。
// 使用：在内置工作流和临时副本上分别生成并严格解码。边界：只验证静态物流及几何，不能代替游戏内连续生产。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/preview"
	"DysonSphereBox/helper/factory"
	"DysonSphereBox/helper/factory/contract"
	"DysonSphereBox/helper/factory/workspacecode"
	"DysonSphereBox/helper/quant"
)

// reserveRequest 职责：构造有实际瓶颈的低档装配。使用：一例核对跨格分拣器，一例核对密铺带段。边界：固定配方和给料，密铺用有实际贴带的行星塔，原直连另验。
func reserveRequest(t *testing.T, dense, capacity bool) (build.Request, quant.Request) {
	t.Helper()
	item, recipe, mode, inputs := 2203, 7, 2, []int{1101, 1201, 1202}
	if dense {
		// 两次生成只比较运输调距，固定本例实际使用的赤道单带。
		// 邻带备用组有独立的限时搜索，启用竞态检测时可能改选不同布局，无法逐件核对。
		req, q := materialRequest(t, 2030, 0, 3, 60, nil, true)
		req.SurfaceLayout.ExpandAdjacent = false
		return req, q
	}
	if capacity {
		item, recipe, mode, inputs = 2901, 10, 2, []int{1101, 1110, 1301, 1202}
	}
	return materialRequest(t, item, recipe, mode, 60, inputs, dense)
}

// materialRequest 职责：在原版数据上固定目标、指定配方和供料。使用：带爪精修及端口回归。边界：零配方使用量化默认选择。
func materialRequest(t *testing.T, item, recipe, mode int, rate float64, inputs []int, dense bool) (build.Request, quant.Request) {
	t.Helper()
	dataset, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	digits, weight, self, power := 2, 1., false, true
	q := quant.Request{
		Dataset: "Vanilla", Targets: []quant.Target{{ItemID: item, RatePerMinute: rate}},
		Settings: quant.Settings{FixedNum: &digits, StackResearchLab: 3, ProliferateItself: &self, MineralizeList: map[string]bool{}},
		Scheme:   quant.Scheme{CostWeight: quant.CostWeight{Space: &weight}, ItemRecipeChoices: map[string]int{}, SchemeForRecipe: make([]quant.RecipeScheme, len(dataset.Recipes))},
	}
	for _, id := range inputs {
		q.Settings.MineralizeList[dataset.ByID[id].Name] = true
	}
	key := dataset.ByID[item].Name
	for j, ix := range dataset.Choices[key] {
		if dataset.Recipes[ix].ID == recipe {
			q.Scheme.ItemRecipeChoices[key] = j + 1
		}
	}
	if recipe > 0 && q.Scheme.ItemRecipeChoices[key] == 0 {
		t.Fatalf("未找到配方 %d", recipe)
	}
	// 首选配方与不指定等价。用分享码约定的规范形式，确保能严格比对量化标识。
	if q.Scheme.ItemRecipeChoices[key] == 1 {
		delete(q.Scheme.ItemRecipeChoices, key)
	}
	plan, err := quant.Solve(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	req := build.Request{Plan: plan, Name: "运输精修回归", Mode: mode, Density: "standard", CandidateConcurrency: 1,
		Setting:       factory.NormalizeCurrentLayoutSetting(build.Setting{BeltLv: 1, InserterLv: 1, MaxLays: 3, NeedPower: &power}),
		SurfaceLayout: &build.SurfaceLayout{Mode: "autoTropic", GridSegment: 200, ExpandAdjacent: true},
	}
	if dense {
		req.Density = "dense"
		req.SurfaceLayout.Mode = "explicitTropic"
		req.SurfaceLayout.LatitudeZone = "equator"
	}
	return req, q
}

// reserveWorkflow 职责：只替换测试副本的两项开关。使用：校验无提案、代价上限与内置启用状态。边界：不更改项目模板。
func reserveWorkflow(t *testing.T, percent string) {
	t.Helper()
	if percent == "" {
		t.Setenv("DSBOX_BLUEPRINT_WORKFLOWS", "")
		return
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("generator/schemes")); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "factory.yaml")
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	contents := strings.NewReplacer("maxExtraPercent: 30", "maxExtraPercent: "+percent, "adjustDenseBelts: true", "adjustDenseBelts: false").Replace(string(b))
	if contents == string(b) || !strings.Contains(contents, "maxExtraPercent: "+percent+",") {
		t.Fatal("未匹配默认运输配置")
	}
	if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DSBOX_BLUEPRINT_WORKFLOWS", dir)
}

// reserveGenerate 职责：回放 v3 差量或 v4 获选快照，对照最终蓝图与统计。使用：一份请求只生成一张图。边界：不得用失败候选或临时网格抵充交付建筑。
func reserveGenerate(t *testing.T, req build.Request, protocol int) (build.Result, blueprint.Document) {
	t.Helper()
	req.EmitPreviewDeltas, req.PreviewProtocolVersion, req.TaskID = protocol != 0, protocol, "refine-transport"
	var mu sync.Mutex
	var winner, snapshot string
	var finished int
	scene := map[string]preview.Building{}
	ctx := t.Context()
	if protocol != 0 {
		ctx = build.WithProgress(ctx, func(e build.Progress) {
			mu.Lock()
			defer mu.Unlock()
			if e.Kind == build.ProgressKindPreviewComplete {
				winner = e.WinnerCandidateID
				finished++
				return
			}
			if protocol == 4 {
				if e.Kind != "preview-snapshot" {
					return
				}
				if e.ChunkIndex == 0 {
					clear(scene)
					snapshot = e.CandidateID
				}
			} else if e.Kind != build.ProgressKindPreviewDelta {
				return
			}
			for _, op := range e.Operations {
				if op.Type == preview.Remove {
					delete(scene, op.ObjectID)
				} else if op.Building != nil {
					scene[op.ObjectID] = *op.Building
				}
			}
		})
	}
	r, err := build.Generate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := blueprint.Decode(r.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	if !doc.ChecksumValid || r.RuleAudit == nil || r.LogisticsSummary == nil || r.Statistics == nil || r.Statistics.BuildingCount != len(doc.Buildings) || r.SourcePlanID != req.Plan.PlanID {
		t.Fatal("缺少校验、统计或原计划身份")
	}
	counts := map[int]int{}
	for _, b := range doc.Buildings {
		counts[int(b.ItemID)]++
	}
	for _, g := range r.Statistics.Buildings {
		counts[g.ItemID] -= g.Count
	}
	for k, n := range counts {
		if n != 0 {
			t.Fatalf("建筑 %d 与统计差 %d", k, n)
		}
	}
	if protocol != 0 {
		mu.Lock()
		defer mu.Unlock()
		if finished != 1 || winner != r.WinnerCandidateID || protocol == 4 && (winner == "" || snapshot != winner) || len(scene) != len(doc.Buildings) {
			t.Fatalf("v%d 获选 %q 快照 %q 结果 %q 完成 %d，预览建筑 %d/%d", protocol, winner, snapshot, r.WinnerCandidateID, finished, len(scene), len(doc.Buildings))
		}
		seen := make([]bool, len(scene))
		for _, v := range scene {
			if v.Index < 0 || int(v.Index) >= len(seen) || seen[v.Index] || v.IsTemporary {
				t.Fatal("正式预览仍有临时对象或重复索引")
			}
			seen[v.Index] = true
			b := doc.Buildings[v.Index]
			if v.ItemID != b.ItemID || v.ModelIndex != b.ModelIndex || v.AreaIndex != b.AreaIndex || v.LocalOffset != b.LocalOffset || v.LocalOffset2 != b.LocalOffset2 {
				t.Fatalf("v%d 正式预览与蓝图第 %d 件不符", protocol, v.Index)
			}
		}
	}
	return r, doc
}

// TestTransportRefinement 验证关闭或超预算保持原图，精修只改指定记录并重新出具完整交付证明。
func TestTransportRefinement(t *testing.T) {
	for _, dense := range []bool{false, true} {
		name, rule, versions := "单件升档", "transport-reserve", []int{3, 4}
		if dense {
			name, rule, versions = "密铺错位", "dense-belt-clearance", []int{4}
		}
		t.Run(name, func(t *testing.T) {
			req, _ := reserveRequest(t, dense, false)
			// 同档调距和升档是两个独立操作。先锁定传输档位，只验证沿原轨移动的点和完整复验。
			req.Setting.LockTransportLevels = dense
			reserveWorkflow(t, "0")
			before, original := reserveGenerate(t, req, 0)
			if !dense {
				reserveWorkflow(t, "1")
				_, limited := reserveGenerate(t, req, 0)
				if !reflect.DeepEqual(original.Buildings, limited.Buildings) {
					t.Fatal("代价超预算后未保留原图")
				}
			}
			reserveWorkflow(t, "")
			for _, protocol := range versions {
				after, doc := reserveGenerate(t, req, protocol)
				if !reflect.DeepEqual(before.Bindings, after.Bindings) || !reflect.DeepEqual(before.LogisticsSummary.ExternalPorts, after.LogisticsSummary.ExternalPorts) || !reflect.DeepEqual(original.Areas, doc.Areas) || len(doc.Buildings) != len(original.Buildings) {
					t.Fatal("运输精修改变了生产线、端口、区域或实体数量")
				}
				passed := false
				for _, c := range after.LogisticsSummary.Checks {
					if c.RuleID == rule && c.Status == "passed" {
						passed = true
					}
					if dense && c.RuleID == "dense-local-belt-margin" {
						t.Fatal("错位后仍有近邻风险")
					}
				}
				if !passed {
					t.Fatalf("缺少 %s 复验", rule)
				}
				changes := 0
				for i, b := range doc.Buildings {
					old := original.Buildings[i]
					if reflect.DeepEqual(old, b) {
						continue
					}
					changes++
					if dense {
						if b.ItemID != 2001 || old.LocalOffset.Z != b.LocalOffset.Z || b.LocalOffset != b.LocalOffset2 {
							t.Fatalf("带段 %d 意外改变高度或类别", i)
						}
						if b.LocalOffset.X != old.LocalOffset.X && b.LocalOffset.Y != old.LocalOffset.Y {
							t.Fatal("单次调距偏离所在轨道")
						}
						b.LocalOffset, b.LocalOffset2 = old.LocalOffset, old.LocalOffset2
					} else {
						if old.ItemID != 2011 || b.ItemID != 2012 || old.ModelIndex == b.ModelIndex {
							t.Fatalf("非一级分拣器升二级 %d", i)
						}
						b.ItemID, b.ModelIndex = old.ItemID, old.ModelIndex
					}
					if !reflect.DeepEqual(old, b) {
						t.Fatalf("第 %d 件存在额外变动", i)
					}
				}
				if (!dense && changes != 3) || (dense && changes != 1) {
					t.Fatalf("变动件数 %d", changes)
				}
			}
		})
	}
}

// TestTransportLevelLock 验证工作台锁定档位后的分享、解码和真实生成，覆盖同档可生成、局部错位、必须升档三条路径。
func TestTransportLevelLock(t *testing.T) {
	reserveWorkflow(t, "")
	for _, c := range []struct{ dense, capacity bool }{{}, {dense: true}, {capacity: true}} {
		req, q := reserveRequest(t, c.dense, c.capacity)
		for _, lock := range []bool{false, true} {
			req.Setting.LockTransportLevels = lock
			code, err := workspacecode.Encode(t.Context(), factorycontract.WorkspaceCodeEncodeRequest{Request: q, Setting: req.Setting, Mode: req.Mode, Density: req.Density, SurfaceLayout: req.SurfaceLayout})
			if err != nil {
				t.Fatal(err)
			}
			saved, err := workspacecode.Decode(t.Context(), code)
			if err != nil {
				t.Fatal(err)
			}
			if saved.Setting.LockTransportLevels != lock || saved.Plan.PlanID != req.Plan.PlanID {
				t.Fatalf("分享码锁定 %t/%t 量化 %s/%s", saved.Setting.LockTransportLevels, lock, saved.Plan.PlanID, req.Plan.PlanID)
			}
			req.Setting = saved.Setting
		}
		if c.capacity {
			if _, err := build.Generate(t.Context(), req); err == nil {
				t.Fatal("分拣器能力不足时锁定档位应返回容量错误")
			} else if !strings.Contains(err.Error(), "分拣") && !strings.Contains(err.Error(), "INSERTER_CAPACITY") {
				t.Fatalf("非预期失败 %v", err)
			}
			req.Setting.LockTransportLevels = false
			r, _ := reserveGenerate(t, req, 0)
			if !strings.Contains(strings.Join(r.Warnings, " "), "自动升档") {
				t.Fatal("解除锁定后未恢复按实际容量选档")
			}
			continue
		}
		r, doc := reserveGenerate(t, req, 0)
		for _, b := range doc.Buildings {
			if b.ItemID > 2001 && b.ItemID <= 2003 || b.ItemID > 2011 && b.ItemID <= 2014 {
				t.Fatalf("锁定一级仍使用 %d", b.ItemID)
			}
		}
		if c.dense && !strings.Contains(strings.Join(r.Warnings, " "), "已错开") {
			t.Fatal("锁定档位不应禁止同档带段错位")
		}
	}
}

// TestTransportTransferBranches 职责：整图回放取料合并和连续编号。使用：原版精炼设备单线和铁块出货反例。
// 边界：不得删除成品出口转接，锁定原档时不得合并。两代预览和统计都必须绑定正式成品。
func TestTransportTransferBranches(t *testing.T) {
	req, _ := materialRequest(t, 2307, 14, 2, 60, []int{1103, 1108, 1301, 1401}, false)
	reserveWorkflow(t, "0")
	before, orig := reserveGenerate(t, req, 0)
	reserveWorkflow(t, "")
	req.Setting.LockTransportLevels = true
	_, locked := reserveGenerate(t, req, 0)
	if !reflect.DeepEqual(orig.Buildings, locked.Buildings) {
		t.Fatal("锁定档位仍改变取料组")
	}
	req.Setting.LockTransportLevels = false
	for _, protocol := range []int{3, 4} {
		after, doc := reserveGenerate(t, req, protocol)
		if len(doc.Buildings) != len(orig.Buildings)-2 || !strings.Contains(strings.Join(after.Warnings, " "), "合并 2 组并联取料") || !reflect.DeepEqual(orig.Areas, doc.Areas) {
			t.Fatal("未按两组并联取料完成合并", after.Warnings)
		}
		// 按位置、方向和过滤器独立建立一对一旧序号映射，不使用生产代码的重编号函数。
		next := 0
		mapped := make([]int, len(orig.Buildings))
		for i, old := range orig.Buildings {
			mapped[i] = -1
			if next < len(doc.Buildings) {
				b := doc.Buildings[next]
				if b.LocalOffset == old.LocalOffset && b.LocalOffset2 == old.LocalOffset2 && b.FilterID == old.FilterID && b.RecipeID == old.RecipeID && (old.ItemID == b.ItemID || old.ItemID == 2011 && b.ItemID == 2012) {
					mapped[i] = next
					next++
					continue
				}
			}
			if old.ItemID != 2011 || old.FilterID <= 0 || old.InputObjIdx < 0 || old.OutputObjIdx < 0 || orig.Buildings[old.InputObjIdx].ItemID != 2001 || orig.Buildings[old.OutputObjIdx].ItemID != 2001 {
				t.Fatalf("撤下了非取料实体 %d", i)
			}
		}
		if next != len(doc.Buildings) {
			t.Fatal("出现额外实体")
		}
		mapIndex := func(idx int32) int32 {
			if idx < 0 {
				return idx
			}
			if int(idx) >= len(mapped) || mapped[idx] < 0 {
				t.Fatalf("引用越界或悬空 #%d", idx)
			}
			return int32(mapped[idx])
		}
		for i, k := range mapped {
			if k < 0 {
				continue
			}
			old, b := orig.Buildings[i], doc.Buildings[k]
			if int(b.Index) != k || mapIndex(old.InputObjIdx) != b.InputObjIdx || mapIndex(old.OutputObjIdx) != b.OutputObjIdx || old.InputFromSlot != b.InputFromSlot || old.OutputToSlot != b.OutputToSlot || !reflect.DeepEqual(old.Parameters, b.Parameters) {
				t.Fatalf("实体 #%d 的边或参数变化", i)
			}
		}
		translate := func(ids []int) []int {
			var out []int
			for _, i := range ids {
				if mapped[i] >= 0 {
					out = append(out, mapped[i])
				}
			}
			return out
		}
		if !reflect.DeepEqual(translate(before.SharedBuildingIndices), after.SharedBuildingIndices) || len(before.Bindings) != len(after.Bindings) {
			t.Fatal("公共设施或生产行映射变化")
		}
		for j, source := range before.Bindings {
			target := after.Bindings[j]
			if source.ProductionIndex != target.ProductionIndex || !reflect.DeepEqual(translate(source.MachineIndices), target.MachineIndices) || !reflect.DeepEqual(translate(source.BuildingIndices), target.BuildingIndices) {
				t.Fatalf("生产行 #%d 错位", j)
			}
		}
		ports := after.LogisticsSummary.ExternalPorts
		if len(ports) != len(before.LogisticsSummary.ExternalPorts) {
			t.Fatal("端口数变化")
		}
		for j, p := range before.LogisticsSummary.ExternalPorts {
			p.BuildingIndex = int(mapIndex(int32(p.BuildingIndex)))
			if !reflect.DeepEqual(p, ports[j]) {
				t.Fatalf("端口 #%d 与旧图不对应", j)
			}
		}
	}
	output, _ := materialRequest(t, 1101, 0, 2, 720, nil, false)
	reserveWorkflow(t, "0")
	_, a := reserveGenerate(t, output, 0)
	reserveWorkflow(t, "")
	r, b := reserveGenerate(t, output, 0)
	if len(a.Buildings) != len(b.Buildings) || strings.Contains(strings.Join(r.Warnings, " "), "并联取料") {
		t.Fatal("成品出货被误当作原料取用")
	}
}

// TestEconomizeTransport 职责：请求三级带与二级爪后验证默认、主动节省以及锁定三种行为。
// 使用：直连铁块的实际蓝图，逐项回读统计、方案码、预览和线路能力。边界：不得移动设备、改变物料方向或篡改外部端口。
func TestEconomizeTransport(t *testing.T) {
	reserveWorkflow(t, "")
	req, q := materialRequest(t, 1101, 1, 1, 60, []int{1001}, true)
	req.Setting.BeltLv, req.Setting.InserterLv = 3, 2
	base, old := reserveGenerate(t, req, 0)
	req.Setting.EconomizeTransport = true
	code, err := workspacecode.Encode(t.Context(), factorycontract.WorkspaceCodeEncodeRequest{Request: q, Setting: req.Setting, Mode: req.Mode, Density: req.Density, SurfaceLayout: req.SurfaceLayout})
	if err != nil {
		t.Fatal(err)
	}
	restored, err := workspacecode.Decode(t.Context(), code)
	if err != nil {
		t.Fatal(err)
	}
	if !restored.Setting.EconomizeTransport || restored.Setting.LockTransportLevels || restored.Plan.PlanID != req.Plan.PlanID {
		t.Fatal("未恢复原有档位和量化身份")
	}
	req.Setting = restored.Setting
	for _, protocol := range []int{3, 4} {
		result, doc := reserveGenerate(t, req, protocol)
		if !strings.Contains(strings.Join(result.Warnings, " "), "省料") || !reflect.DeepEqual(base.Bindings, result.Bindings) || !reflect.DeepEqual(base.LogisticsSummary.ExternalPorts, result.LogisticsSummary.ExternalPorts) || len(doc.Buildings) != len(old.Buildings) {
			t.Fatal("缺少降档说明，或省料改动了原路线和建筑")
		}
		changed := 0
		for k, r := range doc.Buildings {
			prior := old.Buildings[k]
			if prior.ItemID == 2003 {
				if r.ItemID != 2001 || r.ModelIndex == prior.ModelIndex {
					t.Fatalf("第 %d 节未换为一级带", k)
				}
				r.ItemID, r.ModelIndex = prior.ItemID, prior.ModelIndex
				changed++
			}
			if !reflect.DeepEqual(r, prior) {
				t.Fatalf("省料导致额外变更 %d", k)
			}
		}
		if changed == 0 || len(result.LogisticsSummary.Lanes) == 0 {
			t.Fatal("缺少省料对照样本")
		}
		for _, lane := range result.LogisticsSummary.Lanes {
			if lane.CapacityPerMinute > 360 || lane.RatePerMinute > lane.CapacityPerMinute || lane.Utilization > 1 {
				t.Fatalf("线路仍在使用旧带速 %+v", lane)
			}
		}
	}
	req.Setting.LockTransportLevels = true
	_, locked := reserveGenerate(t, req, 0)
	if !reflect.DeepEqual(locked.Buildings, old.Buildings) {
		t.Fatal("锁档时未优先保留原有设备")
	}
}

// TestEqualFeed 职责：核对成品上的同料均分与原始端口。使用：按真实原料入口联合试算正反例。
// 边界：锁定型号仍能查看建议，单口、配送和塔运不向用户承诺接带均分。失败时保留独立的原计划。
func TestEqualFeed(t *testing.T) {
	reserveWorkflow(t, "")
	for _, mode := range []int{1, 2, 3, 4} {
		req, _ := materialRequest(t, 1101, 1, mode, 480, []int{1001}, false)
		req.Setting.LockTransportLevels = true
		r, _ := reserveGenerate(t, req, 0)
		s := r.LogisticsSummary
		status := ""
		for _, c := range s.Checks {
			if c.RuleID == "external-input-equal-share" {
				status = c.Status
			}
		}
		if mode != 1 {
			if status != "" || len(s.InputShares) > 0 {
				t.Fatalf("模式 %d 不应发布直连均分", mode)
			}
			continue
		}
		if status != "passed" || len(s.InputShares) != 1 {
			t.Fatalf("双口铁矿缺少联合均分结论：%s %v", status, s.InputShares)
		}
		g := s.InputShares[0]
		if g.ItemID != 1001 || g.PortCount != 2 || g.RatePerMinute != 240 || g.RatePerMinuteExact.Numerator != "240" || g.RatePerMinuteExact.Denominator != "1" {
			t.Fatalf("每口份额错误：%+v", g)
		}
		total, count := 0., 0
		for _, p := range s.ExternalPorts {
			if p.Kind == "external-input" && p.ItemID == g.ItemID {
				count++
				total += p.RatePerMinute
			}
		}
		if count != g.PortCount || total != 480 {
			t.Fatalf("均分破坏了原始供料：%d 口共 %v", count, total)
		}
	}
	single, _ := materialRequest(t, 1101, 1, 1, 60, []int{1001}, false)
	r, _ := reserveGenerate(t, single, 0)
	for _, c := range r.LogisticsSummary.Checks {
		if c.RuleID == "external-input-equal-share" {
			t.Fatal("单口不应提示多口接线")
		}
	}
	many, _ := materialRequest(t, 2302, 0, 1, 60, nil, false)
	r, _ = reserveGenerate(t, many, 0)
	for _, c := range r.LogisticsSummary.Checks {
		if c.RuleID == "external-input-equal-share" && c.Status == "unverified" && len(r.LogisticsSummary.InputShares) == 0 {
			return
		}
	}
	t.Fatal("未通过联合均分检查的多口图应保留原计划并提示")
}

// TestPhysicalSupplyGroups 职责：对存在共用原料端带的真实全链请求验证均分建议。使用：两条水需求共用一条带，原油有两个独立入口。
// 边界：成品保留两条水流量记录，只有原油可以收到多口均分建议，不能按端口记录的条数指导接线。
func TestPhysicalSupplyGroups(t *testing.T) {
	reserveWorkflow(t, "")
	req, _ := materialRequest(t, 1126, 0, 1, 30, nil, false)
	r, _ := reserveGenerate(t, req, 0)
	origins := map[int]map[int]float64{1000: {}, 1007: {}}
	var water int
	for _, p := range r.LogisticsSummary.ExternalPorts {
		if group := origins[p.ItemID]; group != nil && p.Kind == "external-input" {
			group[p.BuildingIndex] += p.RatePerMinute
			if p.ItemID == 1000 {
				water++
			}
		}
	}
	if water != 2 || len(origins[1000]) != 1 || len(origins[1007]) != 2 {
		t.Fatalf("共用入口样本变化：%d 笔水、%v", water, origins)
	}
	for _, v := range origins[1000] {
		if v != 60 {
			t.Fatalf("共用水口总量 %v", v)
		}
	}
	for _, v := range origins[1007] {
		if v != 360 {
			t.Fatalf("独立原油口额定份额 %v", v)
		}
	}
	g := r.LogisticsSummary.InputShares
	if len(g) != 1 || g[0].ItemID != 1007 || g[0].PortCount != 2 || g[0].RatePerMinute != 360 || g[0].RatePerMinuteExact.Numerator != "360" || g[0].RatePerMinuteExact.Denominator != "1" {
		t.Fatalf("共用端口的计划记录不能阻止其他独立入口试算：%+v", g)
	}
}

// TestPlanTransportHeadroom 职责：验证最终运力使用成图的实际设备，不能用未落地的候选档位代替。
// 使用：对同一分拣瓶颈切换锁档。边界：只检查静态分流，不依据程序耗时或游戏内实产。
func TestPlanTransportHeadroom(t *testing.T) {
	reserveWorkflow(t, "")
	req, _ := reserveRequest(t, false, false)
	for _, locked := range []bool{true, false} {
		req.Setting.LockTransportLevels = locked
		result, _ := reserveGenerate(t, req, 0)
		want := "passed"
		if locked {
			want = "warning"
		}
		n := 0
		for _, c := range result.LogisticsSummary.Checks {
			if c.RuleID == "plan-transport-headroom" {
				n++
				if c.Status != want || c.Message == "" {
					t.Fatalf("锁档 %t 的成品运力状态 %v，预期 %s", locked, c, want)
				}
			}
		}
		if n != 1 {
			t.Fatalf("成图运力说明出现 %d 次", n)
		}
	}
}

// TestPlanTransportRecycle 职责：以原版裂解、重整两种工艺核实回流毛流与启动说明。使用：固定配方和外供。边界：运力说明不能替换蓝图实体或提供启动库存。
func TestPlanTransportRecycle(t *testing.T) {
	reserveWorkflow(t, "")
	for _, tc := range []struct {
		item, recipe int
		inputs       []int
	}{{1120, 58, []int{1114}}, {1114, 121, []int{1120, 1006}}} {
		req, _ := materialRequest(t, tc.item, tc.recipe, 1, 60, tc.inputs, false)
		result, _ := reserveGenerate(t, req, 0)
		seen := 0
		for _, c := range result.LogisticsSummary.Checks {
			switch c.RuleID {
			case "plan-transport-headroom":
				seen++
				if c.Status != "passed" || !strings.Contains(c.Message, "回流") || !strings.Contains(c.Message, "启动") {
					t.Fatalf("配方 %d 的成图说明 %v", tc.recipe, c)
				}
			case "transport-reserve":
				t.Fatalf("回流不得套用自动换档 %v", c)
			}
		}
		if seen != 1 {
			t.Fatalf("配方 %d 的成图说明出现 %d 次", tc.recipe, seen)
		}
	}
}

// TestConveyorClearStationPort 职责：保留原行星塔试例，核对新版源头排布消除贴带后的稳定性。
// 使用：按同一档位对照关闭和开启调距的原始实体。边界：不允许增加无意义的修正或改变外部接口。
func TestConveyorClearStationPort(t *testing.T) {
	req, _ := materialRequest(t, 2002, 0, 3, 60, nil, true)
	req.Setting.LockTransportLevels = true
	reserveWorkflow(t, "0")
	a, x := reserveGenerate(t, req, 0)
	reserveWorkflow(t, "")
	b, y := reserveGenerate(t, req, 4)
	if !reflect.DeepEqual(x.Buildings, y.Buildings) || !reflect.DeepEqual(a.LogisticsSummary.ExternalPorts, b.LogisticsSummary.ExternalPorts) {
		t.Fatal("无风险接驳不应再被移动")
	}
	m := b.LogisticsSummary.Metrics
	if !m.BeltAxisMeasured || m.BeltDiagonalEdges != 0 {
		t.Fatal("出现斜接或丢失轴向度量")
	}
	for _, v := range b.LogisticsSummary.Checks {
		if v.RuleID == "dense-belt-clearance" || v.RuleID == "dense-local-belt-margin" {
			t.Fatal("行星塔仍存在需要纠正的带距", v)
		}
	}
}

// TestConveyorUnchangedInput 职责：保留原密铺直连试例。使用：新机排已经避开这处挤带，核对关闭与开启错位的真实成品。
// 边界：不允许为了生成修正记录而移动无风险的带，也不能因锁档产生额外的几何变化。
func TestConveyorUnchangedInput(t *testing.T) {
	req, _ := materialRequest(t, 1126, 28, 1, 60, []int{1118, 1123, 1120}, true)
	reserveWorkflow(t, "0")
	before, orig := reserveGenerate(t, req, 0)
	reserveWorkflow(t, "")
	for _, lock := range []bool{false, true} {
		req.Setting.LockTransportLevels = lock
		after, doc := reserveGenerate(t, req, 0)
		if !reflect.DeepEqual(orig.Buildings, doc.Buildings) || !reflect.DeepEqual(before.LogisticsSummary.ExternalPorts, after.LogisticsSummary.ExternalPorts) {
			t.Fatal("无近邻风险的原料端发生额外移动或改档")
		}
		for _, c := range after.LogisticsSummary.Checks {
			if c.RuleID == "dense-belt-clearance" || c.RuleID == "dense-local-belt-margin" {
				t.Fatal("原料入口仍需处理贴带问题", c)
			}
		}
	}
}

// TestConveyorThreePorts 职责：核对一分钟 60 个电磁矩阵、120 铁矿、60 铜矿的直接外送线。
// 使用：两种密度均从真实配方重新生成并解码。边界：允许更换机排、带号和塔位，不得牺牲吞吐、重复铁矿物理入口或再引入已消除的折返和重叠。
func TestConveyorThreePorts(t *testing.T) {
	reserveWorkflow(t, "")
	for _, dense := range []bool{false, true} {
		req, _ := materialRequest(t, 6001, 0, 1, 60, nil, dense)
		r, doc := reserveGenerate(t, req, 4)
		s := r.LogisticsSummary
		m := s.Metrics
		if !m.BeltGeometryMeasured || !m.BeltAxisMeasured || m.BeltNarrowReturns != 0 || m.BeltDiagonalEdges != 0 || m.BeltDiagonalRuns != 0 || m.BeltCount <= 0 || m.TotalBeltLengthMeters <= 0 || m.BeltReversals != 0 || m.BeltOverlapGrid > 0 || m.BeltCrossings != 0 || m.BeltAccessDetourGrid > 0 {
			t.Fatalf("存在反走、额外折返、重叠或丢失几何度量，密铺 %t，%+v", dense, m)
		}
		// 原始两版分别为 100 和 251 节，外接线均有折返。保留足够的摆位余地，不固定候选编号或逐节坐标。
		if m.BeltCount >= 100 || m.TotalBeltLengthMeters >= 115 || m.EnvelopeArea > 272 || m.BeltTightTurns > 8 {
			t.Fatalf("相同规模的连线再次拉长或变密，密铺 %t，%+v", dense, m)
		}
		ok := false
		for _, c := range s.Checks {
			if c.RuleID == "plan-transport-headroom" && c.Status == "passed" {
				ok = true
			}
		}
		if !ok {
			t.Fatal("实际成图未通过计划运力复验")
		}
		seen := map[int]int{}
		sum := map[int]float64{}
		for _, port := range s.ExternalPorts {
			id, index := port.ItemID, port.BuildingIndex
			if index < 0 || index >= len(doc.Buildings) || doc.Buildings[index].ItemID != 2001 || id == 6001 && port.Kind != "target-output" || id != 6001 && port.Kind != "external-input" {
				t.Fatal("外口类型或宿主错误", port)
			}
			if orig, ok := seen[id]; ok && orig != index {
				t.Fatal("同料出现额外外接带", id)
			}
			seen[id] = index
			sum[id] += port.RatePerMinute
		}
		if !reflect.DeepEqual(sum, map[int]float64{1001: 120, 1002: 60, 6001: 60}) || seen[1001] == seen[1002] || seen[1001] == seen[6001] || seen[1002] == seen[6001] {
			t.Fatalf("三口流量或实际位置错误，%v %v", sum, seen)
		}
	}
}
