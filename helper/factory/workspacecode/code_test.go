package workspacecode

// 文件职责：从公开编解码入口验证输入增量和物料求解语义；直接检查外壳的校验顺序与体积边界。

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"reflect"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint/build"
	factory "DysonSphereBox/helper/factory"
	contract "DysonSphereBox/helper/factory/contract"
	"DysonSphereBox/helper/quant"
)

// basicWorkspace 模拟工作台显式发送默认设置和全零配方列表的小方案。
func basicWorkspace(t *testing.T) contract.WorkspaceCodeEncodeRequest {
	t.Helper()
	d, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	space := 1.
	return contract.WorkspaceCodeEncodeRequest{Mode: 1, Density: "standard", Request: quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1101, RateExact: "60"}}, Settings: quant.Settings{StackResearchLab: 3}, Scheme: quant.Scheme{CostWeight: quant.CostWeight{Space: &space}, SchemeForRecipe: make([]quant.RecipeScheme, len(d.Recipes))}}}
}

// roundTrip 经过真实求解、文本复制和独立再求解；重新编码必须产生同一分享串。
func roundTrip(t *testing.T, req contract.WorkspaceCodeEncodeRequest) (*contract.WorkspaceCodeDecodeResult, payload) {
	t.Helper()
	code, err := Encode(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := unwrap(code)
	if err != nil {
		t.Fatal(err)
	}
	var p payload
	if err = readJSON(raw, &p); err != nil {
		t.Fatal(err)
	}
	decorated := "\uFEFF \n" + strings.Join(strings.Split(code, ""), "\t\n\u3000\uFEFF") + "\r"
	got, err := Decode(t.Context(), decorated)
	if err != nil {
		t.Fatal(err)
	}
	if got.Plan.PlanID == "" || got.Plan.FlowGraph == nil {
		t.Fatal("未返回重新求解的方案")
	}
	again, err := Encode(t.Context(), contract.WorkspaceCodeEncodeRequest{Name: got.Name, Mode: got.Mode, Density: got.Density, Setting: got.Setting, SurfaceLayout: got.SurfaceLayout, Request: got.Request})
	if err != nil || again != code {
		t.Fatalf("分享串再次编码不一致：%v", err)
	}
	t.Logf("编码 %d 字符，原始 JSON %d 字节", len(code), len(raw))
	return got, p
}

// TestWorkspaceCodeTargets 覆盖最小载荷、分数、多目标及兼容浮点下溢的长精确对象。
func TestWorkspaceCodeTargets(t *testing.T) {
	t.Run("简单目标", func(t *testing.T) {
		req := basicWorkspace(t)
		got, p := roundTrip(t, req)
		// 此向量用独立 CRC32、网络字节序及无填充 Base64URL 计算，固定 v1 的互操作性。
		const sample = "DSBPLAN:1:AKu2y4l7InYiOjEsInQiOlt7ImkiOjExMDEsInIiOiI2MCJ9XX0"
		code, err := Encode(t.Context(), req)
		if err != nil || code != sample {
			t.Fatalf("与 v1 原文编码向量不符：%s，%v", code, err)
		}
		raw, _ := json.Marshal(p)
		if string(raw) != `{"v":1,"t":[{"i":1101,"r":"60"}]}` || got.Request.Targets[0].RatePerMinute != 60 {
			t.Fatalf("默认方案含多余字段：%s", raw)
		}
	})
	t.Run("分数和极小速率", func(t *testing.T) {
		req := basicWorkspace(t)
		req.Request.Targets = []quant.Target{{ItemID: 1101, RateExact: "1/3"}, {ItemID: 1104, Exact: &quant.ExactNumber{Numerator: "1", Denominator: "1" + strings.Repeat("0", 330)}}}
		got, _ := roundTrip(t, req)
		a, b := got.Request.Targets[0], got.Request.Targets[1]
		if a.RateExact != "1/3" || a.RatePerMinute != 1./3 || b.RatePerMinute != 0 || b.Exact == nil || b.Exact.Numerator != "1" || b.Exact.Denominator != "1"+strings.Repeat("0", 330) {
			t.Fatalf("精确速率回放失败：%+v %+v", a, b)
		}
	})
}

// TestWorkspaceCodeMixed 验证截图闭环在定量供煤与锁定熔炉下往返，同时保留未活跃配方、外供与极区选项。
func TestWorkspaceCodeMixed(t *testing.T) {
	req := basicWorkspace(t)
	d, _ := quant.LoadDataset("Vanilla")
	fixed, deliver, power := 4, false, false
	req.Name = "红糖分流"
	req.Mode = 4
	req.Density = "dense"
	req.SurfaceLayout = &build.SurfaceLayout{Mode: "explicitTropic", LatitudeZone: "north-high", GridSegment: 200, ExpandAdjacent: true}
	req.Setting = build.Setting{BeltLv: 3, NeedPower: &power, RequestStationWarpers: true, StationInputPilerLevel: 3, EnableFlowMonitor: true}
	q := &req.Request
	q.Targets = []quant.Target{{ItemID: 6002, RateExact: "60"}}
	q.FixedSupplies = []quant.FixedSupply{{ItemID: 1006, RateExact: "80", Mode: "exact"}}
	q.PinnedRecipes = []quant.PinnedRecipe{{RecipeID: 17, MainItemID: 1109, RateExact: "40", DeliverProduct: &deliver}}
	q.Extensions = []quant.RecipeExtension{{RecipeID: 58, MainItemID: 1109, ConsumeItemID: 1114, Role: "cycle"}}
	q.Settings.FixedNum = &fixed
	q.Settings.MineralizeList = map[string]bool{"铁矿": true, "铜矿": false}
	q.Scheme.ItemRecipeChoices = map[string]int{"金刚石": 2, "铁块": 1}
	q.Scheme.SchemeForRecipe[d.RecipeByID[1]] = quant.RecipeScheme{Building: 1}
	got, p := roundTrip(t, req)
	actual := got.Request
	if p.Choices[d.ByName["金刚石"].ID] != d.Recipes[d.Choices["金刚石"][1]].ID || len(p.Choices) != 1 || len(p.Groups) != 1 || !reflect.DeepEqual(p.Groups[0].IDs, []int{1}) || len(p.Minerals) != 1 {
		t.Fatal("配方或物品未按非默认原型编号表达")
	}
	if got.Name != req.Name || got.Mode != 4 || got.Density != "dense" || got.Setting.BeltLv != 3 || *got.Setting.NeedPower || got.Setting.StationInputPilerLevel != 3 || !got.Setting.EnableFlowMonitor || got.SurfaceLayout.LatitudeZone != "north-high" {
		t.Fatal("布局恢复不完整")
	}
	if *actual.Settings.FixedNum != 4 || !actual.Settings.MineralizeList["铁矿"] || actual.Scheme.ItemRecipeChoices["金刚石"] != 2 || !reflect.DeepEqual(actual.Scheme.SchemeForRecipe, q.Scheme.SchemeForRecipe) || actual.FixedSupplies[0].RatePerMinute != 80 || actual.PinnedRecipes[0].RateExact != "40" || *actual.PinnedRecipes[0].DeliverProduct || !reflect.DeepEqual(actual.Extensions, q.Extensions) {
		t.Fatal("混合驱动或方案覆盖丢失")
	}
	if len(got.Plan.Productions) != 4 || got.Plan.MachineCount != 17 {
		t.Fatal("闭环求解结果与预期不符")
	}
}

// TestWorkspaceCodePinnedCount 验证仅按台数锁定、零外供配额、零空间权重及显式平面布局。
func TestWorkspaceCodePinnedCount(t *testing.T) {
	req := basicWorkspace(t)
	req.Request.Targets = nil
	req.Request.PinnedRecipes = []quant.PinnedRecipe{{RecipeID: 1, MainItemID: 1101, MachineCountExact: "1"}}
	req.Request.FixedSupplies = []quant.FixedSupply{{ItemID: 1002, RateExact: "0", Mode: "cap"}}
	zero := 0.
	req.Request.Scheme.CostWeight = quant.CostWeight{Space: &zero, Power: 0.5}
	req.SurfaceLayout = &build.SurfaceLayout{Mode: "planar"}
	got, _ := roundTrip(t, req)
	pin := got.Request.PinnedRecipes[0]
	if pin.MachineCountExact != "1" || pin.MachineCount != 1 || pin.RateExact != "" || pin.Exact != nil || pin.DeliverProduct != nil ||
		got.Request.FixedSupplies[0].RateExact != "0" || got.Request.FixedSupplies[0].Mode != "cap" ||
		*got.Request.Scheme.CostWeight.Space != 0 || got.Request.Scheme.CostWeight.Power != 0.5 || got.SurfaceLayout.Mode != "planar" {
		t.Fatal("锁定台数、显式零值或平面配置未正确还原")
	}
}

// TestWorkspaceCodeGroupedOverrides 覆盖大量非活跃配方的同类设备选择，并检查原生 deflate 确实被选中。
func TestWorkspaceCodeGroupedOverrides(t *testing.T) {
	req := basicWorkspace(t)
	d, _ := quant.LoadDataset("Vanilla")
	count := 0
	for i, r := range d.Recipes {
		if len(r.Factories) > 1 {
			req.Request.Scheme.SchemeForRecipe[i] = quant.RecipeScheme{Building: 1}
			count++
		}
	}
	got, p := roundTrip(t, req)
	if len(p.Groups) != 1 || len(p.Groups[0].IDs) != count || !reflect.DeepEqual(req.Request.Scheme.SchemeForRecipe, got.Request.Scheme.SchemeForRecipe) {
		t.Fatal("批量配方覆盖未正确分组或恢复")
	}
	code, _ := Encode(t.Context(), req)
	packet, _ := base64.RawURLEncoding.DecodeString(code[len(prefix):])
	if packet[0] != 1 {
		t.Fatal("大方案未压缩")
	}
	t.Logf("设备覆盖 %d 条配方", count)
}

// TestWorkspaceCodeRejectsInvalid 校验文本、压缩、版本及输入错误不能交付计划；超限数据在解析业务结构前拒绝。
func TestWorkspaceCodeRejectsInvalid(t *testing.T) {
	valid, err := Encode(t.Context(), basicWorkspace(t))
	if err != nil {
		t.Fatal(err)
	}
	packet, _ := base64.RawURLEncoding.DecodeString(valid[len(prefix):])
	packet[len(packet)-1] ^= 1
	var compressed bytes.Buffer
	w, _ := flate.NewWriter(&compressed, flate.BestSpeed)
	_, _ = w.Write(bytes.Repeat([]byte{' '}, maxPayload+1))
	_ = w.Close()
	packetFor := func(flag byte, p []byte) string {
		header := make([]byte, 5)
		header[0] = flag
		binary.BigEndian.PutUint32(header[1:], crc32.ChecksumIEEE(p))
		return prefix + base64.RawURLEncoding.EncodeToString(append(header, p...))
	}
	cases := map[string]string{
		"bad":                                   "PLAN_E_FORMAT",
		strings.Replace(valid, ":1:", ":2:", 1): "PLAN_E_VERSION",
		valid + "=":                             "PLAN_E_FORMAT",
		prefix + base64.RawURLEncoding.EncodeToString(packet): "PLAN_E_CHECKSUM",
		prefix + "AA":                                             "PLAN_E_FORMAT",
		packetFor(1, compressed.Bytes()):                          "PLAN_E_TOO_LARGE",
		packetFor(9, []byte("{}")):                                "PLAN_E_FORMAT",
		packetFor(1, []byte{1, 2, 3}):                             "PLAN_E_FORMAT",
		packetFor(0, []byte(`{"v":1,"plan":{}}`)):                 "PLAN_E_FORMAT",
		packetFor(0, []byte(`{"v":2}`)):                           "PLAN_E_VERSION",
		packetFor(0, []byte(`{"v":1,"g":[{"b":1,"r":[99999]}]}`)): "PLAN_E_FORMAT",
		packetFor(0, []byte(`{"v":1,"s":{"beltLv":99}}`)):         "GEN_E_LAYOUT",
		packetFor(0, []byte(`{"v":1,"t":[{"i":1101,"r":"0"}]}`)):  "Q_E_BAD_REQUEST",
	}
	for code, want := range cases {
		got, err := Decode(t.Context(), code)
		if got != nil || factory.Status(err).Code != want {
			t.Errorf("期望 %s，实际 %v", want, err)
		}
	}
	if got, err := Decode(t.Context(), valid[:len(valid)-4]); got != nil || err == nil {
		t.Fatal("截断编码未被拒绝")
	}
}
