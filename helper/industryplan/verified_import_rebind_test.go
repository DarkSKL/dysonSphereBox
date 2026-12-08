package industryplan

import (
	"reflect"
	"slices"
	"testing"
)

// TestOrderManualImportPorts 保留同货种采矿、进口与制造使用原顺序，不把报价顺序当实物变化。
func TestOrderManualImportPorts(t *testing.T) {
	importOre := Port{Kind: "import", ItemID: 1001, PeerPlanetID: 703, RatePerMinute: 1858.4767071479582}
	mineOre := Port{Kind: "mining", ItemID: 1001, RatePerMinute: 1.1220927919930546}
	importCube := Port{Kind: "import", ItemID: 6004, PeerPlanetID: 6004, RatePerMinute: 256}
	supplyCube := importCube
	supplyCube.PeerPlanetID = 301
	baseline := []Port{importOre, mineOre, importCube}
	trial := []Port{mineOre, supplyCube, importOre}
	got, ok := orderManualImportPorts(baseline, trial)
	if !ok || !slices.Equal(got, []Port{importOre, mineOre, supplyCube}) ||
		!slices.Equal(trial, []Port{mineOre, supplyCube, importOre}) {
		t.Fatalf("不能按原货单顺序只换对端：%v，接受=%v", got, ok)
	}
	jitter := supplyCube
	jitter.RatePerMinute += 1e-8
	stock := supplyCube
	stock.StorageItems = 1
	supplyOther := importCube
	supplyOther.PeerPlanetID = 302
	for _, pair := range [][2][]Port{
		{baseline, {mineOre, jitter, importOre}},
		{baseline, {mineOre, stock, importOre}},
		{{importCube, importCube}, {supplyCube, supplyOther}},
		{{importCube, importOre}, {supplyCube, supplyCube}},
		{{importCube, supplyOther}, {supplyCube, {Kind: "import", ItemID: 6004, PeerPlanetID: 303, RatePerMinute: 256}}},
		{{{Kind: "export", ItemID: 6004, PeerPlanetID: 6004, RatePerMinute: 256}}, {{Kind: "export", ItemID: 6004, PeerPlanetID: 301, RatePerMinute: 256}}},
	} {
		if _, ok := orderManualImportPorts(pair[0], pair[1]); ok {
			t.Fatalf("不唯一或物理合同不完全等价：%v → %v", pair[0], pair[1])
		}
	}
}

// TestRebindImportPeers 核对只换路由标签，原成品、分段通量及库存均保持原样。
func TestRebindImportPeers(t *testing.T) {
	importPort := Port{ItemID: 1001, Kind: "import", PeerPlanetID: 201, RatePerMinute: 30, StorageItems: 100}
	second := Port{ItemID: 1001, Kind: "import", PeerPlanetID: 202, RatePerMinute: 20, StorageItems: 60}
	export := Port{ItemID: 1101, Kind: "export", PeerPlanetID: 203, RatePerMinute: 50}
	east, west := importPort, importPort
	east.RatePerMinute, east.StorageItems = 12, 35
	west.RatePerMinute, west.StorageItems = 18, 65
	marker := new(int)
	old := verifiedLayout{
		site:   PlanetPlan{PlanetID: 101, ManualRoutes: true, Ports: []Port{importPort, second, export}},
		actual: PlanetActual{Ports: []Port{east, west, second, export}, Artifact: marker},
	}
	next := old.site
	next.Ports = slices.Clone(next.Ports)
	next.Ports[0].PeerPlanetID = 301
	got, ok := old.rebindImportPeers(next)
	east.PeerPlanetID, west.PeerPlanetID = 301, 301
	if !ok || got.Artifact != marker || !reflect.DeepEqual(got.Ports, []Port{east, west, second, export}) {
		t.Fatalf("实物回执没有等量重签：%+v accepted=%v", got, ok)
	}
	if old.actual.Ports[0].PeerPlanetID != 201 || old.site.Ports[0] != importPort {
		t.Fatal("旧工包被改写")
	}

	for _, tc := range []struct {
		name string
		edit func(*verifiedLayout, *PlanetPlan)
	}{
		{"自动航线", func(_ *verifiedLayout, n *PlanetPlan) { n.ManualRoutes = false }},
		{"端口顺序", func(_ *verifiedLayout, n *PlanetPlan) { n.Ports[0], n.Ports[1] = n.Ports[1], n.Ports[0] }},
		{"每口吞吐而非同货合计", func(_ *verifiedLayout, n *PlanetPlan) { n.Ports[0].RatePerMinute++; n.Ports[1].RatePerMinute-- }},
		{"每口储量而非同货合计", func(_ *verifiedLayout, n *PlanetPlan) { n.Ports[0].StorageItems++; n.Ports[1].StorageItems-- }},
		{"出口对端", func(_ *verifiedLayout, n *PlanetPlan) { n.Ports[2].PeerPlanetID = 401 }},
		{"重复消耗旧对端", func(o *verifiedLayout, _ *PlanetPlan) { o.site.Ports[1].PeerPlanetID = 201 }},
		{"重复消耗新对端", func(_ *verifiedLayout, n *PlanetPlan) { n.Ports[0].PeerPlanetID = 202 }},
		{"混入额外旧回执", func(o *verifiedLayout, _ *PlanetPlan) {
			x := o.actual.Ports[0]
			x.PeerPlanetID = 301
			o.actual.Ports = append(o.actual.Ports, x)
		}},
		{"缺少已验库存", func(o *verifiedLayout, _ *PlanetPlan) { o.actual.Ports[0].StorageItems-- }},
		{"缺少已验吞吐", func(o *verifiedLayout, _ *PlanetPlan) { o.actual.Ports[0].RatePerMinute-- }},
		{"改变出船计划", func(_ *verifiedLayout, n *PlanetPlan) { n.VesselCount++ }},
		{"改变塔数", func(_ *verifiedLayout, n *PlanetPlan) { n.StationCount++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, trial := old, next
			base.site.Ports, base.actual.Ports, trial.Ports = slices.Clone(base.site.Ports), slices.Clone(base.actual.Ports), slices.Clone(trial.Ports)
			tc.edit(&base, &trial)
			if _, ok := base.rebindImportPeers(trial); ok {
				t.Fatal("物理合同变化不得复用")
			}
		})
	}
}
