package environment

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"DysonSphereBox/helper/industryplan"
	work "DysonSphereBox/helper/industryworkspace"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// TestIndustrySelectionLifecycle 确认选档只接受授权目录返回的 ID，坏档及撤销授权不会保留可用结果。
func TestIndustrySelectionLifecycle(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "测试.dsv"), []byte("未完成存档"), 0600); err != nil {
		t.Fatal(err)
	}
	s := IndustryPlannerService{}
	if _, err := s.ListSaves(); err == nil {
		t.Fatal("未选目录就列出了存档")
	}
	files, err := s.useRoot(dir, false)
	if err != nil || len(files) != 1 {
		t.Fatal("存档目录扫描失败", err)
	}
	if _, err := s.SelectSave(filepath.Join(dir, "测试.dsv")); err == nil {
		t.Fatal("接受了路径作为 ID")
	}
	if _, err := s.SelectSave(files[0].ID); err == nil {
		t.Fatal("损坏存档被接受")
	}
	if _, err := s.Start(work.Request{SaveID: files[0].ID, SnapshotID: "过期快照"}); err == nil {
		t.Fatal("没有有效快照就能发起规划")
	}
	s.RevokeRead()
	if _, err := s.GetTask(0); err == nil {
		t.Fatal("撤销授权后仍能读取任务")
	}
}

// TestIndustryPlacementMap 核对单星查询、过期任务和撤销授权，不启动规划。
func TestIndustryPlacementMap(t *testing.T) {
	s := IndustryPlannerService{
		root: t.TempDir(), task: work.Task{ID: 10, State: "ready"},
		bundle: &work.Bundle{Report: work.Report{Exportable: true, Planets: []work.PlanetSheet{
			{ID: 101, Name: "选中星球"}, {ID: 102, Name: "未选星球"},
		}}},
	}
	if _, err := s.ReadPlacementMap(9, 101); err == nil {
		t.Fatal("接受了旧任务")
	}
	page, err := s.ReadPlacementMap(10, 101)
	if err != nil || !strings.Contains(page, "选中星球") || strings.Contains(page, "未选星球") {
		t.Fatalf("单星定位错误：%v", err)
	}
	s.RevokeRead()
	if _, err := s.ReadPlacementMap(10, 101); err == nil {
		t.Fatal("撤销授权后仍能读取定位图")
	}
}

// TestIndustryByproductPreview 职责：核对主单和模式影响候选、撤销后拒绝预览；使用：绑定服务回归；边界：不启动任务或读取地形。
func TestIndustryByproductPreview(t *testing.T) {
	s := IndustryPlannerService{
		root: t.TempDir(), readContext: t.Context(), snapshot: &saveanalysis.Snapshot{},
		selection: work.Selection{SaveID: "save", SnapshotID: "snapshot"},
		world: industryplan.World{
			Planets: []industryplan.Planet{{ID: 101, StarID: 1, Buildable: true}},
			ResolveResources: func(_ context.Context, _ int64) ([]industryplan.Resource, bool, error) {
				t.Fatal("加工预览不得启动矿源调查")
				return nil, false, nil
			},
		},
	}
	req := work.Request{
		SaveID: s.selection.SaveID, SnapshotID: s.selection.SnapshotID,
		Planning: industryplan.Request{
			Quant:               quant.Request{Targets: []quant.Target{{ItemID: 1120, RatePerMinute: 30}}},
			ByproductProductIDs: []int{999999}, // 不依赖已经选中的加工品。
		},
	}
	isPlastic := func(p quant.Target) bool { return p.ItemID == 1115 }
	for _, supplement := range []bool{false, true} {
		req.Planning.AllowByproductSupplement = supplement
		preview, err := s.PreviewByproductProducts(req)
		// 量化结果同时携带精确速率，按值核对，避免比较 Exact 指针地址。
		want := []quant.ItemRate{{ItemID: 1114, Name: "精炼油", RatePerMinute: 60,
			Exact: &quant.ExactNumber{Numerator: "60", Denominator: "1", Decimal: "60"}}}
		if err != nil || !reflect.DeepEqual(preview.Leftovers, want) {
			t.Fatalf("主单净余料应为 60 精炼油，实际 %+v，错误 %v", preview.Leftovers, err)
		}
		if slices.ContainsFunc(preview.Products, isPlastic) != supplement {
			t.Fatalf("塑料需要补料，补料=%t 时实际候选 %+v", supplement, preview.Products)
		}
	}
	req.Planning.Quant.Targets = append(req.Planning.Quant.Targets, quant.Target{ItemID: 1114, RatePerMinute: 60})
	preview, err := s.PreviewByproductProducts(req)
	if err != nil || preview.Leftovers == nil || preview.Products == nil || len(preview.Leftovers) != 0 || len(preview.Products) != 0 {
		t.Fatalf("主单交付已经用完精炼油，两个列表应为空，实际 %+v，错误 %v", preview, err)
	}
	if s.task.ID != 0 || s.nextID != 0 {
		t.Fatal("预览启动了规划任务")
	}
	s.RevokeRead()
	if _, err := s.PreviewByproductProducts(req); err == nil {
		t.Fatal("撤销授权后仍可预览旧快照")
	}
}

// TestIndustryDesktopSaveSession 通过实际绑定服务覆盖读档、替代任务、取消、预览分片及撤销后的过期响应。
func TestIndustryDesktopSaveSession(t *testing.T) {
	sample := os.Getenv("DSP_SAVE_SAMPLE")
	if sample == "" {
		t.Skip("未指定真实存档副本")
	}
	s := IndustryPlannerService{}
	files, err := s.useRoot(filepath.Dir(sample), false)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, f := range files {
		if filepath.Base(f.RelativePath) == filepath.Base(sample) {
			id = f.ID
			break
		}
	}
	if id == "" {
		t.Fatal("真实存档未进入目录清单")
	}
	selected, err := s.SelectSave(id)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	r := work.Request{SaveID: id, SnapshotID: selected.SnapshotID, Planning: industryplan.Request{CenterPlanetID: 301, Profile: "low", EnableMining: &off, Quant: quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 30}}}}}
	poll := func(id int64, desired string) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			state, err := s.GetTask(id)
			if err != nil {
				t.Fatal(err)
			}
			if state.State == desired {
				return
			}
			if state.State != "running" && state.State != "cancelling" {
				t.Fatal("任务终态与预期不符", state)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("等待状态超时", desired)
	}
	first, err := s.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel(first.ID)
	poll(first.ID, "cancelled")
	if _, err = s.GetReport(first.ID); err == nil {
		t.Fatal("已取消的任务仍有可导出结果")
	}
	retired, err := s.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	// 桥接每次重新反序列化请求，使用单独的目标切片以复现正常客户端调用。
	r.Planning.Quant.Targets = []quant.Target{{ItemID: 1101, RatePerMinute: 36}}
	current, err := s.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetTask(retired.ID); err == nil {
		t.Fatal("旧任务仍可查询")
	}
	s.Cancel(retired.ID)
	poll(current.ID, "ready")
	report, err := s.GetReport(current.ID)
	if err != nil || !report.Exportable || len(report.Planets) != 1 || report.Targets[0].RatePerMinute != 36 {
		t.Fatal("完整报告未归属最新任务", err)
	}
	chunk, err := s.ReadBlueprint(current.ID, report.Planets[0].ID, 0)
	if err != nil || !strings.HasPrefix(chunk.Text, "BLUEPRINT:") {
		t.Fatal("当前星球蓝图预览失败", err)
	}
	s.RevokeRead()
	if _, err = s.ReadBlueprint(current.ID, report.Planets[0].ID, 0); err == nil {
		t.Fatal("关闭存档后仍可读取旧蓝图")
	}
}

// TestIndustryDesktopExternalPhotonLimit 职责：通过实际绑定服务核对输入、结果和导出；使用：指定一份可读原版验收档；边界：仅建小样，文件导出写入临时目录。
func TestIndustryDesktopExternalPhotonLimit(t *testing.T) {
	sample := os.Getenv("DSP_PHOTON_SAVE")
	if sample == "" {
		t.Skip("未指定可读的原版 16.dsv 验收副本")
	}
	s := IndustryPlannerService{}
	t.Cleanup(s.RevokeRead)
	// 走原生目录选择器确认后的入口，只授权独立验收副本所在目录。
	files, err := s.useRoot(filepath.Dir(sample), false)
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(files, func(f EnvironmentSaveItem) bool { return filepath.Base(f.RelativePath) == filepath.Base(sample) })
	if index < 0 {
		t.Fatal("验收档未进入授权目录清单")
	}
	selection, err := s.SelectSave(files[index].ID)
	if err != nil {
		t.Fatal(err)
	}
	invalid := work.Request{SaveID: selection.SaveID, SnapshotID: selection.SnapshotID}
	invalid.Planning.Dyson = industryplan.DysonSettings{Mode: "external", ExternalPhotonLimitPerMinute: photonTestLimit(-1)}
	if _, err := s.Start(invalid); err == nil || !strings.Contains(err.Error(), "非负数") {
		t.Fatalf("绑定服务接受了负上限：%v", err)
	}
	for _, tc := range []struct {
		name, limitField string
		limit            *float64
		required, gap    float64
		multiple         bool
		power            string
		facility         int
		target           int
	}{
		{name: "omitted", required: 1.25},
		{name: "null", limitField: `,"externalPhotonLimitPerMinute":null`, required: 1.25},
		{name: "zero", limitField: `,"externalPhotonLimitPerMinute":0`, limit: photonTestLimit(0), required: 1.25, gap: 1.25},
		{name: "zero-no-demand", limitField: `,"externalPhotonLimitPerMinute":0`, limit: photonTestLimit(0), target: 1101},
		{name: "lower", limitField: `,"externalPhotonLimitPerMinute":0.75`, limit: photonTestLimit(.75), required: 1.25, gap: .5},
		{name: "equal", limitField: `,"externalPhotonLimitPerMinute":1.25`, limit: photonTestLimit(1.25), required: 1.25},
		{name: "higher", limitField: `,"externalPhotonLimitPerMinute":2.5`, limit: photonTestLimit(2.5), required: 1.25},
		{name: "multiple-equal", limitField: `,"externalPhotonLimitPerMinute":3.75`, limit: photonTestLimit(3.75), required: 3.75, multiple: true},
		{name: "multiple-short", limitField: `,"externalPhotonLimitPerMinute":2.5`, limit: photonTestLimit(2.5), required: 3.75, gap: 1.25, multiple: true},
		{name: "fixed-power-short", limitField: `,"externalPhotonLimitPerMinute":1.25`, limit: photonTestLimit(1.25), required: 4.85, gap: 3.6, power: "fixed"},
		{name: "multiple-fixed-power-short", limitField: `,"externalPhotonLimitPerMinute":3.75`, limit: photonTestLimit(3.75), required: 7.35, gap: 3.6, multiple: true, power: "fixed"},
		{name: "auto-power-unlimited", required: 4.85, power: "auto", facility: 2210},
		{name: "auto-power-replaced", limitField: `,"externalPhotonLimitPerMinute":1.25`, limit: photonTestLimit(1.25), required: 1.25, power: "auto", facility: 2203},
	} {
		t.Run(tc.name, func(t *testing.T) {
			off := false
			itemID := tc.target
			if itemID == 0 {
				itemID = 1122
			}
			req := work.Request{SaveID: selection.SaveID, SnapshotID: selection.SnapshotID,
				Options: work.Options{TechnologyMode: "custom", BeltLevel: 3, InserterLevel: 3},
				Planning: industryplan.Request{CenterPlanetID: 301, Profile: "low", EnableMining: &off, EnableLogistics: &off,
					Quant: quant.Request{Targets: []quant.Target{{ItemID: itemID, RatePerMinute: 1.25}},
						Settings: quant.Settings{MineralizeList: map[string]bool{"临界光子": true}}},
				},
			}
			if err := json.Unmarshal([]byte(`{"mode":"external"`+tc.limitField+`}`), &req.Planning.Dyson); err != nil {
				t.Fatal(err)
			}
			if tc.multiple {
				req.Planning.TargetPlanetIDs = []int64{301, 204}
				req.Planning.Quant.Targets = append(req.Planning.Quant.Targets, quant.Target{ItemID: 1122, RatePerMinute: 2.5})
			}
			if tc.power != "" {
				req.Options.Power, req.Options.Fuel = true, true
				req.Planning.Energy = industryplan.EnergySettings{Default: industryplan.EnergyChoice{Mode: tc.power, FacilityID: 2210}, AllowedFacilityIDs: []int{2210, 2203}}
				req.Planning.Quant.Settings.MineralizeList["湮灭约束球"] = true
				req.Planning.Quant.Settings.MineralizeList["钛合金"] = true
			}
			task, err := s.Start(req)
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(40 * time.Second)
			for task.State != "ready" && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
				task, err = s.GetTask(task.ID)
				if err != nil || task.State != "running" && task.State != "ready" {
					t.Fatalf("任务未生成报告：%+v %v", task, err)
				}
			}
			report, err := s.GetReport(task.ID)
			if err != nil {
				t.Fatal(err)
			}
			supply := report.ExternalPhotonSupply
			if supply == nil || math.Abs(supply.RequiredPerMinute-tc.required) > 1e-9 || math.Abs(supply.ShortfallPerMinute-tc.gap) > 1e-9 ||
				(supply.LimitPerMinute == nil) != (tc.limit == nil) || tc.limit != nil && *supply.LimitPerMinute != *tc.limit {
				t.Fatalf("外供收支不符：%+v", supply)
			}
			wireReport, err := json.Marshal(supply)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s exportable=%v 光子=%s 星数=%d", report.Status, report.Exportable, wireReport, len(report.Planets))
			if tc.gap > 0 {
				if report.Status != "infeasible" || report.Exportable {
					t.Fatalf("超额方案不应可导出：%+v", report)
				}
				for _, export := range []func(int64) (string, error){s.ExportPack, s.ExportToLibrary} {
					if path, err := export(task.ID); path != "" || err == nil || !strings.Contains(err.Error(), "完整施工方案尚未生成") {
						t.Fatalf("导出未在打开对话框前拒绝：%q %v", path, err)
					}
				}
				return
			}
			if report.Status != "conditional" || !report.Exportable {
				t.Fatalf("玩家来料条件应可核验导出：%s %v %v", report.Status, report.Warnings, report.Issues)
			}
			declared := 0.0
			for _, input := range report.External {
				if input.ItemID == 1208 && input.Kind == "declared-input" {
					declared += input.RatePerMinute
				}
			}
			if math.Abs(declared-tc.required) > 1e-9 {
				t.Fatalf("两处外供声明形成了错误的实际来料：%g，预期 %g", declared, tc.required)
			}
			if tc.multiple && (len(report.Planets) != 2 || !slices.ContainsFunc(report.Routes, func(route industryplan.Route) bool { return route.Interstellar })) {
				t.Fatalf("多星用例未覆盖内部中转：星球 %d，路线 %+v", len(report.Planets), report.Routes)
			}
			if tc.facility != 0 && (len(report.Planets) != 1 || report.Planets[0].Power == nil || report.Planets[0].Power.FacilityID != tc.facility) {
				t.Fatalf("获选电源应为 %d：%+v", tc.facility, report.Planets)
			}
			b, err := s.completed(task.ID)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "photon"+b.ExportExtension())
			if err := b.Export(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// photonTestLimit 保存测试表中的显式量，和省略的 nil 区分。
func photonTestLimit(limit float64) *float64 { return &limit }
