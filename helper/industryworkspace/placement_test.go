package industryworkspace

// 文件职责：核对原版零朝向光标、同星分图回退以及盒子和导出共用的定位说明。
// 使用：直接重放已编码的小图，不启动规划器或游戏。

import (
	"bytes"
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestPlacementCursor 验证按开图后的真实切换顺序搜索，包含原版的偶数中心格修正。
func TestPlacementCursor(t *testing.T) {
	for _, c := range []struct {
		name                string
		x, y, width, height int
		multi               bool
		switches, ox, oy    int
	}{
		{"默认", 0, 0, 31, 13, false, 0, 0, 0},
		{"单区一次", 10, 0, 31, 13, false, 1, 5, 0},
		{"单区两次", 9, 3, 31, 13, false, 2, 9, 3},
		{"单行跳过第一锚点", 7, 0, 31, 1, false, 1, 7, 0},
		{"单列跳过第一锚点", 0, 7, 1, 31, false, 1, 0, 7},
		{"单区偶数中心修正", 9, 0, 10, 13, false, 1, 5, 0},
		{"多区默认只移动纬度", 0, 3, 31, 13, true, 0, 0, 3},
		{"多区一次", 9, 3, 31, 13, true, 1, 9, 3},
		{"多区横向中心用第二次", 8, 3, 16, 13, true, 2, 4, 3},
		{"多区纵向中心不可达", 3, 6, 31, 12, true, -1, 0, 0},
		{"超出主区域", 32, 2, 31, 13, true, -1, 0, 0},
		{"跨经线回绕", -991, 2, 31, 13, true, 1, 9, 2},
		{"高纬不按赤道格数计算", 0, 100, 31, 130, true, -1, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := sheetTestDocument()
			d.CursorOffset = blueprint.PointInt{}
			if !c.multi {
				d.Areas = d.Areas[:1]
			}
			d.Areas[0].Width = int16(c.width)
			d.Areas[0].Height = int16(c.height)
			p := PlanetSheet{Longitude: -float64(c.x) * .36, Latitude: -float64(c.y) * .36}
			offset, n, ok := originCursor(&p, &d)
			if ok != (c.switches >= 0) || ok && (n != c.switches || int(offset.X) != c.ox || int(offset.Y) != c.oy) {
				t.Fatalf("偏移 %+v，切换 %d，可用 %v", offset, n, ok)
			}
		})
	}
}

// TestPlacementReadings 覆盖半分取整、跨经线和极点。矿机中心的读数提示不能污染鼠标操作。
func TestPlacementReadings(t *testing.T) {
	for _, c := range []struct {
		lon, lat float64
		want     string
	}{
		{33.0750017048, 29.7, "北纬29°42′　东经33°05′（临界读数，也可能显示东经33°04′）"},
		{-32.17499, -36.9, "南纬36°54′　西经32°10′（临界读数，也可能显示西经32°11′）"},
		{720, 90, "北纬90°00′　0°00′"},
		{-540, -90, "南纬90°00′　180°00′"},
		{359.64, 0, "0°00′　西经0°22′"},
		{0, -1.0 / 120, "0°00′（临界读数，也可能显示南纬0°01′）　0°00′"},
	} {
		if got := mineLocationText(c.lon, c.lat); got != c.want {
			t.Errorf("读数 %q，预期 %q", got, c.want)
		}
		if strings.Contains(guideFor(&PlanetSheet{Longitude: c.lon, Latitude: c.lat}, false, 0).Instruction, "临界") {
			t.Error("鼠标施工点不应出现两个读数")
		}
	}
}

// TestPlacementInvalidOrCancelled 无效坐标、取消及末张损坏都不能留下部分施工图。
func TestPlacementInvalidOrCancelled(t *testing.T) {
	doc := sheetTestDocument(sheetTestBuilding(0, 2201, 44))
	part := ConstructionPart{Code: sheetTestCode(t, doc), Buildings: 1}
	for _, p := range []PlanetSheet{{Latitude: math.NaN()}, {Longitude: math.Inf(-1)}, {Latitude: -91}, {ID: 1}, {ID: 2}} {
		b := Bundle{Codes: map[int64]string{}}
		ctx, cancel := context.WithCancel(t.Context())
		parts := []ConstructionPart{part}
		switch p.ID {
		case 1:
			cancel()
		case 2:
			parts = append(parts, ConstructionPart{Code: "损坏"})
		}
		err := b.addSheets(ctx, &p, parts)
		cancel()
		if err == nil || len(b.Codes) != 0 || p.Placement != nil || len(p.Sheets) != 0 || b.Report.BlueprintCount != 0 {
			t.Fatalf("不应发布：%+v，错误 %v", p, err)
		}
	}
}

// TestPlacementSheets 原有地基和实体保持原位，任一分图不等价时全星回退。
func TestPlacementSheets(t *testing.T) {
	d := sheetTestDocument(sheetTestBuilding(0, 2201, 44))
	d.CursorOffset = blueprint.PointInt{}
	d.Reform = &blueprint.ReformData{Rects: []blueprint.ReformRect{{W: 6, H: 1, Data: 224}}}
	parts, err := SplitConstructionBlueprint(t.Context(), sheetTestCode(t, d), 1, 4)
	if err != nil || len(parts) != 3 {
		t.Fatalf("分图失败 %v", err)
	}
	for _, fallback := range []bool{false, true} {
		if fallback {
			last := &parts[len(parts)-1]
			other := sheetTestDecode(t, *last)
			other.Areas[0].Width++
			last.Code = sheetTestCode(t, other)
		}
		b := Bundle{Codes: map[int64]string{}, Report: Report{Exportable: true, ExportName: "铁块"}}
		p := PlanetSheet{ID: 102, Name: "定位星", Longitude: -3.24, Latitude: -1.08}
		if err := b.addSheets(t.Context(), &p, parts); err != nil {
			t.Fatal(err)
		}
		if p.Longitude != -3.24 || p.Latitude != -1.08 || p.Placement == nil {
			t.Fatal("未保留几何原点和鼠标落点")
		}
		g := p.Placement
		if fallback && (g.Mode != "original" || g.Longitude != p.Longitude || g.Latitude != p.Latitude || g.Switches != 0) ||
			!fallback && (g.Mode != "origin" || g.Longitude != 0 || g.Latitude != 0 || g.Switches != 1) {
			t.Fatalf("错误落点 %+v", g)
		}
		for i, s := range p.Sheets {
			a := sheetTestDecode(t, parts[i])
			n, err := blueprint.Decode(b.Codes[s.ID], true)
			if err != nil {
				t.Fatal(err)
			}
			want := blueprint.PointInt{X: 9, Y: 3}
			if fallback {
				want = a.CursorOffset
			}
			if n.CursorOffset != want || n.CursorTargetArea != a.CursorTargetArea || !reflect.DeepEqual(a.Areas, n.Areas) || !reflect.DeepEqual(a.Buildings, n.Buildings) || !reflect.DeepEqual(a.Reform, n.Reform) {
				t.Fatalf("分图 %d 发生几何变化或没有整体回退", i)
			}
			if !strings.HasPrefix(n.Description, g.Instruction+"\n") || strings.Contains(n.Description, "12.000000°") {
				t.Fatal(n.Description)
			}
		}
		b.Report.Planets = []PlanetSheet{p}
		page, err := b.PlacementMap(t.Context(), p.ID)
		if err != nil || !strings.Contains(page, g.Instruction) || !strings.Contains(b.instructions(), g.Instruction) {
			t.Fatalf("定位指令与导出不符 %v", err)
		}
	}
}

// TestPlacementPageScope 单星查询不得泄露其他星球数据，旧清单没有定位字段时按原位显示。
func TestPlacementPageScope(t *testing.T) {
	b := Bundle{Report: Report{Exportable: true, Planets: []PlanetSheet{{ID: 101, Name: "</script><script>alert(1)</script>", Latitude: -1.08, Longitude: 359.64}, {ID: 102, Name: "另一颗星"}}}}
	page, err := b.PlacementMap(t.Context(), 101)
	if err != nil || strings.Contains(page, "另一颗星") || strings.Contains(page, "<script>alert") || !strings.Contains(page, "南纬1°05′　西经0°22′") {
		t.Fatalf("单星地标或转义错误 %v", err)
	}
	for _, id := range []int64{0, 103} {
		if _, err = b.PlacementMap(t.Context(), id); err == nil {
			t.Fatal("接受了无施工图的星球")
		}
	}
	var book bytes.Buffer
	if err = b.writePlacementPage(context.Background(), &book, 0, "全书"); err != nil || !strings.Contains(book.String(), "另一颗星") {
		t.Fatalf("整本定位页缺少星球 %v", err)
	}
}
