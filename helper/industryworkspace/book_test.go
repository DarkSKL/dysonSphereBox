package industryworkspace

// 文件职责：从正式导出入口验证游戏蓝图书的文件、标题和重名保护；使用：小样本回归与给定 1302 旧产线的单星重放。

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

func TestBlueprintBookAndShareUseTheSameSheets(t *testing.T) {
	doc := sheetTestDocument(sheetTestBuilding(0, 2201, 44))
	doc.Reform = &blueprint.ReformData{Rects: []blueprint.ReformRect{{W: 6, H: 1, Data: 224}}}
	parts, err := SplitConstructionBlueprint(context.Background(), sheetTestCode(t, doc), 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	b := Bundle{Report: Report{ExportName: "电磁矩阵-600每分钟", Exportable: true, SaveName: "回归样本&存档", Tick: 123}, Codes: map[int64]string{}}
	site := PlanetSheet{ID: 101, Name: "施工星", Star: "恒星", Longitude: 82, Latitude: 3, Buildings: 1, FoundationCells: 6}
	verifyBookExport(t, t.TempDir(), &b, site, parts)
}

// TestSingleBlueprintLocationFirst 核对整星单图的默认文件名、预览和原版标题，保留原交付目录名。
func TestSingleBlueprintLocationFirst(t *testing.T) {
	const target = "宇宙矩阵-2000每分钟"
	const title = "重光 - 2号星-1302-宇宙矩阵-2000每分钟"
	b := Bundle{Report: Report{ExportName: target, Exportable: true}, Codes: map[int64]string{}}
	site := PlanetSheet{ID: 1302, Name: "重光 - 2号星"}
	code := sheetTestCode(t, sheetTestDocument(sheetTestBuilding(0, 2201, 44)))
	if err := b.addSheets(t.Context(), &site, []ConstructionPart{{Code: code, Kind: "whole", Buildings: 1}}); err != nil {
		t.Fatal(err)
	}
	b.Report.Planets = []PlanetSheet{site}
	if site.Sheets[0].Name != title || site.File != target+"/"+title+".txt" || b.ExportFilename() != title+".txt" {
		t.Fatalf("整星图的名称或目录不符：%s，%s", site.File, b.ExportFilename())
	}
	file := filepath.Join(t.TempDir(), b.ExportFilename())
	if err := b.Export(file); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil || string(raw) != b.Codes[site.ID] {
		t.Fatalf("导出的单图与预览内容不一致：%v", err)
	}
	doc, err := blueprint.Decode(string(raw), true)
	if err != nil || doc.Name != title {
		t.Fatalf("游戏内标题不符：%s，%v", doc.Name, err)
	}
}

// TestConstructionGuideDistinguishesPlayerTransfersAndStartup 职责：区分玩家运输、仓储、外排和能源开工条件；使用：核验蓝图书与 ZIP 的共用说明；边界：仓满时间只适用于实际缓冲。
func TestConstructionGuideDistinguishesPlayerTransfersAndStartup(t *testing.T) {
	off := false
	req := industryplan.Request{Quant: quant.Request{Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 60}}},
		CenterPlanetID: 101, DeliveryPlanetIDs: map[int]int64{1101: 101}, EnableLogistics: &off}
	world := industryplan.World{Planets: []industryplan.Planet{
		{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true},
		{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{50000}, Resources: []industryplan.Resource{{ItemID: 1001, Kind: "solid", Count: 200}}},
	}}
	plan, err := industryplan.Plan(t.Context(), req, world, nil, nil)
	if err != nil || len(plan.Routes) == 0 {
		t.Fatalf("手动运输样例缺少路线：%v", err)
	}
	b := Bundle{Report: Report{External: plan.External, Routes: plan.Routes}}
	for _, p := range plan.Planets {
		b.Report.Planets = append(b.Report.Planets, PlanetSheet{ID: p.PlanetID, Ports: p.Ports})
	}
	b.Report.Planets = append(b.Report.Planets, PlanetSheet{ID: 103, Name: "仓储星", Ports: []industryplan.Port{
		{Kind: "storage", ItemID: 1114, RatePerMinute: 50, StorageItems: 1000},
		{Kind: "external-export", ItemID: 1120, RatePerMinute: 10},
	}})
	b.Report.External = append(b.Report.External, industryplan.External{Kind: "battery-startup", PlanetID: 103, ItemID: 2206}, industryplan.External{Kind: "solar-conditions", PlanetID: 103})
	guide := b.instructions()
	for _, want := range []string{"玩家运输 102 → 101　铁矿 60", "持续消纳精炼油 50", "空仓约 20.0 分钟装满", "持续消纳氢 10", "投入第一批空蓄电器", "确认日照并充满跨夜蓄电器"} {
		if !strings.Contains(guide, want) {
			t.Errorf("施工说明缺少 %q", want)
		}
	}
	for _, bad := range []string{"持续消纳铁矿", "外供 103"} {
		if strings.Contains(guide, bad) {
			t.Errorf("施工说明误报 %q", bad)
		}
	}
}

// TestOrbitalSupplyReplanExports 职责：验证气态采集缺口转持续外供后的正式导出。
// 使用：同一合成快照运行分工、原版整星蓝图生成和两种导出；边界：不读玩家存档和蓝图库。
func TestOrbitalSupplyReplanExports(t *testing.T) {
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	iceRate, hydrogenRate := 1.0, 0.5
	ice := resourceCapacity(saveanalysis.PlanetResource{ItemID: 1011, Kind: "gas", Source: "generated", Rate: &iceRate})
	hydrogen := resourceCapacity(saveanalysis.PlanetResource{ItemID: 1120, Kind: "gas", Source: "generated", Rate: &hydrogenRate})
	world := industryplan.World{
		Planets: []industryplan.Planet{
			{ID: 101, StarID: 1, Buildable: true, ResourcesKnown: true},
			{ID: 102, StarID: 1, Buildable: true, ResourcesKnown: true, Position: [3]float64{50000}},
			{ID: 103, StarID: 1, ResourcesKnown: true, Resources: []industryplan.Resource{ice, hydrogen}},
			{ID: 201, StarID: 2, ResourcesKnown: true, Resources: []industryplan.Resource{ice}},
		},
		RemoteRules: func(from, to, item int64) (bool, bool) { return false, from == 201 && to == 101 && item == 1011 },
	}
	sites := map[int64]Site{
		101: {ID: 101, Name: "收货一号星", Star: "回归星系"},
		102: {ID: 102, Name: "收货二号星", Star: "回归星系"},
		103: {ID: 103, Name: "气态三号星", Star: "回归星系", Gas: true},
		201: {ID: 201, Name: "禁止供货星", Star: "相邻星系", Gas: true},
	}
	on := true
	req := industryplan.Request{
		CenterPlanetID: 101, TargetPlanetIDs: []int64{101, 102}, EnableOrbitalCollectors: &on,
		Quant: quant.Request{Targets: []quant.Target{{ItemID: 1011, RatePerMinute: 37.5}, {ItemID: 1120, RatePerMinute: 19}},
			Settings: quant.Settings{MineralizeList: map[string]bool{"氢": true}}},
	}
	initial, err := industryplan.Plan(t.Context(), req, world, nil, nil)
	if err != nil || initial.Status != "infeasible" || !slices.ContainsFunc(initial.External, func(e industryplan.External) bool {
		return e.Kind == "collector-placement" && e.ItemID == 1011 && e.PlanetID == 101
	}) {
		t.Fatalf("原计划应受气态星粘贴限制：%+v %v", initial.External, err)
	}
	initialBundle := Bundle{Report: Report{External: initial.External}}
	initialBundle.annotateOrbitalSupply(world, sites, data)
	if guide := initialBundle.instructions(); !strings.Contains(guide, "加入「持续外供物品」后重新规划") || !strings.Contains(guide, "先在收货星确认") {
		t.Fatalf("未核验的原方案缺少重算或接入提示：\n%s", guide)
	}

	req.Quant.Settings.MineralizeList["可燃冰"] = true
	water, height := int64(0), float64(0)
	plan, err := industryplan.Plan(t.Context(), req, world, func(ctx context.Context, p industryplan.PlanetPlan) (industryplan.PlanetActual, error) {
		result, err := planet.Generate(ctx, planet.ProductionRequest{Plan: p, Resources: saveanalysis.PlanetResourceDetail{
			Planet:  saveanalysis.PlanetResourceSummary{PlanetID: p.PlanetID},
			Terrain: saveanalysis.PlanetTerrain{WaterSource: "generated", WaterItemID: &water, WaterHeight: &height},
		}})
		actual := result.Actual
		actual.Artifact = result
		return actual, err
	}, nil)
	if err != nil || !plan.Verified || plan.Status != "conditional" || len(plan.Planets) != 2 {
		t.Fatalf("持续外供应得到两颗固态星的已核验方案：%s %v %v", plan.Status, plan.Warnings, err)
	}
	b := &Bundle{Plan: plan, Codes: map[int64]string{}, Report: Report{
		Exportable: true, ExportName: productionName(data, req.Quant.Targets, plan.AchievedTargets), SaveName: "合成回归存档",
		GameVersion: "0.10.35.29151", Tick: 123, CenterPlanetID: plan.CenterPlanetID, Targets: req.Quant.Targets,
		External: plan.External, Routes: plan.Routes, Status: plan.Status,
	}}
	b.Request.Planning = req
	for _, p := range plan.Planets {
		actual := plan.Actuals[p.PlanetID]
		layout := actual.Artifact.(planet.ProductionResult)
		site := sites[p.PlanetID]
		sheet := PlanetSheet{ID: site.ID, Name: site.Name, Star: site.Star, Ports: actual.Ports,
			Longitude: layout.Anchor.Longitude * 180 / math.Pi, Latitude: layout.Anchor.Latitude * 180 / math.Pi, Direction: layout.Direction,
			Buildings: layout.BuildingCount, Stations: layout.StationCount, PowerMW: p.Plan.PowerMW}
		part := ConstructionPart{Code: layout.Blueprint, Buildings: layout.BuildingCount, Kind: "whole"}
		if err := b.addSheets(t.Context(), &sheet, []ConstructionPart{part}); err != nil {
			t.Fatal(err)
		}
		b.Report.Planets = append(b.Report.Planets, sheet)
	}
	t.Run("all-banned", func(t *testing.T) {
		blockedWorld := world
		blockedWorld.RemoteRules = func(from, to, item int64) (bool, bool) {
			return false, (from == 103 || from == 201) && to == 101 && item == 1011
		}
		blocked := *b
		blocked.Report.External = slices.Clone(b.Report.External)
		blocked.annotateOrbitalSupply(blockedWorld, sites, data)
		guide, report := exportedOrbitalGuide(t, &blocked)
		if !slices.ContainsFunc(report.External, func(e industryplan.External) bool {
			return e.Kind == "declared-input" && e.ItemID == 1011 && e.PlanetID == 101 && e.RatePerMinute == 37.5 && e.OrbitalSupply == nil
		}) {
			t.Errorf("全部禁运时可燃冰应保持普通外供：%+v", report.External)
		}
		if !strings.Contains(guide, "外供 101　可燃冰 37.5 件/分钟") {
			t.Errorf("全部禁运时缺少普通外供说明：\n%s", guide)
		}
		for _, forbidden := range []string{"轨道采集", "采集星", "专用星际物流塔", "气态三号星", "禁止供货星"} {
			if strings.Contains(guide, forbidden) {
				t.Errorf("全部禁运时导出误报 %q", forbidden)
			}
		}
	})
	b.annotateOrbitalSupply(world, sites, data)
	guide, report := exportedOrbitalGuide(t, b)
	for _, want := range []string{
		"持续外供　可燃冰　固态收货星 收货一号星（101）　需 37.5 件/分钟", "也可用其他持续供货方式", "加入「持续外供物品」后重新规划",
		"满足外供等条件后的规划净交付　回归星系 / 收货一号星　可燃冰 37.5 件/分钟",
		"采集星未指定。存档资源候选", "回归星系 / 气态三号星（103）", "赤道手动放置轨道采集器",
		"蓝图已核验该物料的本地外供接入口", "「星际需求」", "启用「轨道采集器」", "装入运输船",
		"保留它的航线和站组", "不加入规划站组", "持续收货尚待原版游戏验证", "外供 102　氢 19 件/分钟",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("施工说明缺少 %q", want)
		}
	}
	if strings.Contains(guide, "禁止供货星") || strings.Count(guide, "采集星未指定") != 1 {
		t.Fatalf("误报气态采集来源：\n%s", guide)
	}
	if !slices.ContainsFunc(report.External, func(e industryplan.External) bool {
		return e.Kind == "declared-input" && e.PlanetID == 101 && e.ItemID == 1011 && e.RatePerMinute == 37.5 && e.PeerPlanetID == 0 &&
			e.OrbitalSupply != nil && slices.Equal(e.OrbitalSupply.Candidates, []industryplan.OrbitalCandidate{{PlanetID: 103, Name: "回归星系 / 气态三号星"}})
	}) || !slices.ContainsFunc(report.External, func(e industryplan.External) bool {
		return e.ItemID == 1120 && e.OrbitalSupply == nil
	}) {
		t.Fatalf("归档中的候选或普通外供语义不符：%+v", report.External)
	}
	t.Logf("分享 ZIP 与蓝图书的完整施工说明：\n%s", guide)
}

// exportedOrbitalGuide 职责：复读两种正式导出的说明与归档报告；使用：对比轨道采集提示；边界：只写临时目录。
func exportedOrbitalGuide(t *testing.T, b *Bundle) (string, Report) {
	t.Helper()
	output := t.TempDir()
	packPath := filepath.Join(output, b.Report.ExportName+".zip")
	if err := b.Export(packPath); err != nil {
		t.Fatal(err)
	}
	book, err := b.WriteBook(output)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := zip.OpenReader(packPath)
	if err != nil {
		t.Fatal(err)
	}
	defer pack.Close()
	var guide string
	var record struct{ Report Report }
	for _, entry := range pack.File {
		switch entry.Name {
		case "施工说明.txt":
			guide = string(bookZipEntry(t, entry))
		case "规划记录.json":
			if err := json.Unmarshal(bookZipEntry(t, entry), &record); err != nil {
				t.Fatal(err)
			}
		}
	}
	page, err := os.ReadFile(filepath.Join(book, "施工说明.html"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, start := strings.Cut(string(page), `<pre style="white-space:pre-wrap;font:1rem/1.6 system-ui,sans-serif">`)
	body, _, end := strings.Cut(body, "</pre>")
	if !start || !end || guide == "" || html.UnescapeString(body) != guide {
		t.Fatal("分享 ZIP 与蓝图书的说明正文须一致")
	}
	return guide, record.Report
}

// TestOrbitalSupplyWithoutSource 职责：验证缺少可靠采集星时的回退；使用：早期诊断与无关外供；边界：同一物料编号本身不构成来源证据。
func TestOrbitalSupplyWithoutSource(t *testing.T) {
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	b := Bundle{Report: Report{External: []industryplan.External{
		{PlanetID: 101, ItemID: 1011, Kind: "collector-disabled", RatePerMinute: 9},
		{PlanetID: 102, ItemID: 1011, Kind: "collector-placement", RatePerMinute: 11},
		{PlanetID: 201, ItemID: 1011, Kind: "declared-input", RatePerMinute: 12},
	}, Planets: []PlanetSheet{{ID: 101, Name: "固态收货星"}, {ID: 102, Name: "固态施工星"}, {ID: 201}}}}
	world := industryplan.World{
		Planets: []industryplan.Planet{
			{ID: 103, Resources: []industryplan.Resource{{ItemID: 1011, Kind: "orbital", Source: "candidate", BaseRatePerMinute: 99}}},
			{ID: 104, Resources: []industryplan.Resource{{ItemID: 1011, Kind: "orbital", Source: "generated", BaseRatePerMinute: 60}}},
		},
		RemoteRules: func(from, to, item int64) (bool, bool) { return false, from == 104 && item == 1011 },
	}
	b.annotateOrbitalSupply(world, map[int64]Site{101: {ID: 101}, 102: {ID: 102}, 201: {ID: 201}, 103: {ID: 103, Gas: true}, 104: {ID: 104, Gas: true}}, data)
	for _, e := range b.Report.External[:2] {
		if e.OrbitalSupply == nil || len(e.OrbitalSupply.Candidates) != 0 {
			t.Errorf("%s 应保留空候选诊断：%+v", e.Kind, e.OrbitalSupply)
		}
	}
	if b.Report.External[2].OrbitalSupply != nil {
		t.Errorf("证据不足或禁运时不应给普通外供添加轨道采集提示：%+v", b.Report.External[2])
	}
	guide := b.instructions()
	for _, want := range []string{
		"收货星 固态收货星（101）　需 9 件/分钟", "收货星 固态施工星（102）　需 11 件/分钟",
		"当前没有可用的轨道采集候选", "加入「持续外供物品」后重新规划", "外供 201　可燃冰 12 件/分钟",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("缺少 %q", want)
		}
	}
	for _, forbidden := range []string{"103", "104", "存档资源候选", "蓝图已核验", "赤道手动放置", "「星际需求」", "专用星际物流塔"} {
		if strings.Contains(guide, forbidden) {
			t.Errorf("施工说明误报 %q", forbidden)
		}
	}
	b.Report.External = b.Report.External[2:]
	if guide := b.instructions(); strings.Contains(guide, "轨道采集") || !strings.Contains(guide, "外供 201　可燃冰 12 件/分钟") {
		t.Fatalf("普通订单的说明被改变：\n%s", guide)
	}
}

// TestReplayPlanet1302Book 只使用显式指定的历史验收 ZIP 和输出目录，重放全线中 1302 星的三张图，不访问玩家蓝图库。
func TestReplayPlanet1302Book(t *testing.T) {
	oldPack, output := os.Getenv("DSP_BOOK_1302_SOURCE"), os.Getenv("DSP_BOOK_1302_OUTPUT")
	if oldPack == "" || output == "" {
		t.Skip("未指定 1302 历史包和独立输出目录")
	}
	source, err := zip.OpenReader(oldPack)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	b := Bundle{Codes: make(map[int64]string)}
	var original string
	for _, entry := range source.File {
		switch entry.Name {
		case "蓝图/1302.txt":
			original = string(bookZipEntry(t, entry))
		case "规划记录.json":
			if err := json.Unmarshal(bookZipEntry(t, entry), &b); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(b.Report.Planets) != 48 || len(b.Report.Targets) != 1 || b.Report.Targets[0] != (quant.Target{ItemID: 6006, RatePerMinute: 2000}) {
		t.Fatalf("提供的历史包不是已验收的 48 星产线")
	}
	var site PlanetSheet
	for _, p := range b.Report.Planets {
		if p.ID == 1302 {
			site = p
		}
	}
	if site.Buildings != 67096 || site.FoundationCells != 70944 {
		t.Fatal("1302 施工摘要与原样本不符")
	}
	parts, err := SplitConstructionBlueprint(context.Background(), original, 1048576, 45000)
	if err != nil || len(parts) != 3 || parts[0].FoundationCells != 45000 || parts[1].FoundationCells != 25944 || parts[2].Buildings != 67096 {
		t.Fatalf("1302 分图不符：%v", err)
	}
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	identity, err := os.ReadFile(filepath.Join(filepath.Dir(oldPack), "save-identity.json"))
	if err != nil {
		t.Fatal(err)
	}
	var save struct{ Path string }
	if err := json.Unmarshal(identity, &save); err != nil || save.Path == "" {
		t.Fatalf("无法确认原存档：%v", err)
	}
	b.Report.SaveName = filepath.Base(save.Path)
	b.Report.ExportName = productionName(data, b.Report.Targets, b.Report.AchievedTargets)
	if b.Report.ExportName != "宇宙矩阵-2000每分钟" {
		t.Fatal(b.Report.ExportName)
	}
	b.Report.BlueprintCount = 0
	b.Report.Planets = nil
	b.Report.Warnings = append(b.Report.Warnings, "本包用于重放历史全线中重光 2 号星的分图和蓝图库导出，其他 47 颗星球见历史全线报告。")
	verifyBookExport(t, output, &b, site, parts)
}

func bookZipEntry(t *testing.T, file *zip.File) []byte {
	t.Helper()
	r, err := file.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// verifyBookExport 检查初次写库、同名再写、分享 ZIP 的独占写入以及目录和原版标题一致性。
func verifyBookExport(t *testing.T, output string, b *Bundle, site PlanetSheet, parts []ConstructionPart) {
	t.Helper()
	if err := b.addSheets(context.Background(), &site, parts); err != nil {
		t.Fatal(err)
	}
	b.Report.Planets = []PlanetSheet{site}
	library := filepath.Join(output, "蓝图库")
	if err := os.MkdirAll(library, 0700); err != nil {
		t.Fatal(err)
	}
	first, err := b.WriteBook(library)
	if err != nil || filepath.Base(first) != b.Report.ExportName {
		t.Fatalf("首次写入蓝图书：%s %v", first, err)
	}
	second, err := b.WriteBook(library)
	if err != nil || second != first+" (2)" {
		t.Fatalf("重导应保留第一本并编号：%s %v", second, err)
	}
	share := filepath.Join(output, b.ExportFilename())
	if filepath.Base(share) != b.Report.ExportName+".zip" {
		t.Fatal("多张图的分享包应沿用交付目标命名")
	}
	if err := b.Export(share); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(share)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Export(share); err == nil {
		t.Fatal("覆盖了已有同名 ZIP")
	}
	after, err := os.ReadFile(share)
	if err != nil || sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("第二次导出改动了原 ZIP")
	}
	pack, err := zip.NewReader(bytes.NewReader(after), int64(len(after)))
	if err != nil {
		t.Fatal(err)
	}
	directories, err := os.ReadDir(library)
	if err != nil || len(directories) != 2 || !directories[0].IsDir() || !directories[1].IsDir() {
		t.Fatal("蓝图库内应仅有两本按顺序编号的书")
	}
	for _, book := range []string{first, second} {
		guide, err := os.ReadFile(filepath.Join(book, "施工说明.html"))
		if err != nil || !strings.Contains(string(guide), html.EscapeString(b.instructions())) {
			t.Fatalf("%s 缺少可离线查看的施工说明", book)
		}
		files, err := filepath.Glob(filepath.Join(book, "*.txt"))
		if err != nil || len(files) != len(parts) {
			t.Fatalf("%s 的原版可见施工图数与实际分图不一致", book)
		}
		for i, file := range files {
			s := site.Sheets[i]
			kind := "地基"
			if parts[i].Kind == "buildings" {
				kind = "建筑"
			}
			title := fmt.Sprintf("%s-%d-%02d%s-%s", site.Name, site.ID, i+1, kind, b.Report.ExportName)
			if s.Name != title || filepath.Base(file) != title+".txt" {
				t.Fatalf("蓝图库标题或施工顺序有误：%s", file)
			}
			raw, err := os.ReadFile(file)
			if err != nil || string(raw) != b.Codes[s.ID] {
				t.Fatalf("目录中的施工图与已核验文本不一致：%s", s.Name)
			}
			doc, err := blueprint.Decode(string(raw), true)
			if err != nil || doc.Name != title || !strings.Contains(doc.Description, b.Report.SaveName) || !strings.Contains(doc.Description, fmt.Sprintf("第 %d/%d 张", i+1, len(parts))) {
				t.Fatalf("原生蓝图标题或施工说明不符：%s %v", title, err)
			}
		}
	}
	var extras []string
	for i, entry := range pack.File {
		if i < len(parts) {
			s := site.Sheets[i]
			if entry.Name != s.File || s.File != b.Report.ExportName+"/"+s.Name+".txt" || string(bookZipEntry(t, entry)) != b.Codes[s.ID] {
				t.Fatalf("ZIP 的目录、顺序或蓝图内容不符：%s", entry.Name)
			}
		} else {
			extras = append(extras, entry.Name)
			if entry.Name == "施工说明.txt" && string(bookZipEntry(t, entry)) != b.instructions() {
				t.Fatal("分享 ZIP 的施工说明与蓝图书不一致")
			}
		}
	}
	slices.Sort(extras)
	if !slices.Equal(extras, []string{"施工说明.html", "施工说明.txt", "规划记录.json"}) {
		t.Fatalf("ZIP 附件位置或文件数不符：%v", extras)
	}
	t.Logf("%s 共 %d 张；同名书 %s；分享包 %s；重导前后 SHA256 %x", first, len(parts), second, share, sha256.Sum256(after))
}
