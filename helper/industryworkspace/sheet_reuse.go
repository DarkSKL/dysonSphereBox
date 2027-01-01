package industryworkspace

// 文件职责：在同一订单的多轮分货中复用未变化的施工图与原始塔位。
// 使用：由生成任务逐星发布。边界：不保留已分配的船机、货槽、翘曲器、站组及供电结论。

import (
	"context"
	"math"
	"slices"
)

// sheetPublications 每星只保留最近一次成功发布的静态内容，不跨订单或并发工地共享。
type sheetPublications map[int64]*sheetPublication

// sheetSource 包含完整施工文本以外影响投影、定位和说明的输入，星球 ID 是外层索引。
type sheetSource struct {
	star, name, export, save       string
	tick                           int64
	longitude, latitude, direction uint64
}

// sheetPublication 中的分图尚未分配本轮编号，塔和槽只含从原图解码得到的设置。
type sheetPublication struct {
	source    sheetSource
	parts     []ConstructionPart
	guide     PlacementGuide
	sheets    []BlueprintSheet
	codes     []string
	towers    []*freightTower
	localEnds []freightTower
	planetary []int64
	peak      float64
}

// add 从相同施工步骤恢复投影，任何输入改变均重新解码整星。
func (cache sheetPublications) add(ctx context.Context, b *Bundle, site *PlanetSheet, parts []ConstructionPart) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.freight == nil {
		delete(cache, site.ID)
		return b.addSheets(ctx, site, parts)
	}
	source := sheetSource{
		star: site.Star, name: site.Name, export: b.Report.ExportName, save: b.Report.SaveName, tick: b.Report.Tick,
		longitude: math.Float64bits(site.Longitude), latitude: math.Float64bits(site.Latitude), direction: math.Float64bits(site.Direction),
	}
	if saved := cache[site.ID]; saved != nil && source == saved.source && slices.Equal(parts, saved.parts) {
		return saved.install(ctx, b, site)
	}
	delete(cache, site.ID)
	p, err := b.prepareSheets(ctx, site, parts, true)
	if err != nil {
		return err
	}
	if err := p.install(ctx, b, site); err != nil {
		return err
	}
	if cache != nil {
		p.source, p.parts = source, slices.Clone(parts)
		cache[site.ID] = p
	}
	return nil
}

// install 为本轮核定每塔启动负荷并生成独立账目，重新按当前全线图数编号。
func (p *sheetPublication) install(ctx context.Context, b *Bundle, site *PlanetSheet) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// readFreightTowers 只填实物标量和槽的父指针。配载产生的映射及航线始终只写入副本。
	var towers []*freightTower
	if len(p.towers) > 0 {
		towers = make([]*freightTower, len(p.towers))
		for i, source := range p.towers {
			t := *source
			for j := range t.slots {
				t.slots[j].tower = &t
			}
			towers[i] = &t
		}
	}
	actual := b.Plan.Actuals[site.ID]
	if len(actual.Charging) > 0 || len(p.planetary) > 0 && actual.Power != nil {
		start, err := verifyStationStartup(site.ID, towers, actual.Charging)
		if err != nil {
			return err
		}
		start.reserve = actual.StartupReserveMW
		start.planetary = slices.Clone(p.planetary)
		if b.startup == nil {
			b.startup = make(map[int64]stationStartup)
		}
		b.startup[site.ID] = start
	}
	for i, s := range p.sheets {
		// 最后一张保留星球编号供整星预览，其他编号随本轮前序工地的图数变化。
		s.ID = site.ID
		if i != len(p.sheets)-1 {
			s.ID = -int64(b.Report.BlueprintCount + i + 1)
		}
		b.Codes[s.ID] = p.codes[i]
		site.File = s.File
		site.Sheets = append(site.Sheets, s)
	}
	for i := range site.MinePlacements {
		m := &site.MinePlacements[i]
		m.PositionText = mineLocationText(m.Longitude, m.Latitude)
	}
	guide := p.guide
	site.Placement = &guide
	if b.freight != nil {
		b.freight.towers[site.ID] = towers
		delete(b.freight.localEnds, site.ID)
		if len(p.localEnds) > 0 {
			if b.freight.localEnds == nil {
				b.freight.localEnds = make(map[int64][]freightTower)
			}
			// 同一施工文本可以重复发布，末端槽只能指向本轮自己的投影。
			ends := slices.Clone(p.localEnds)
			for i := range ends {
				ends[i].slots[0].tower = &ends[i]
			}
			b.freight.localEnds[site.ID] = ends
		}
	}
	b.Report.BlueprintCount += len(p.sheets)
	b.recordStationCharging(site, p.peak)
	return nil
}
