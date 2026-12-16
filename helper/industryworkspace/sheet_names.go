package industryworkspace

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/quant"
)

// productionName 按玩家的交付顺序合并同一物品，扩产时同时保留目标和可以净交付的产量。
func productionName(data *quant.Dataset, targets, achieved []quant.Target) string {
	requested, produced := map[int]float64{}, map[int]float64{}
	var order []int
	for _, t := range targets {
		if _, found := requested[t.ItemID]; !found {
			order = append(order, t.ItemID)
		}
		requested[t.ItemID] += t.RatePerMinute
	}
	for _, t := range achieved {
		produced[t.ItemID] += t.RatePerMinute
	}
	names := make([]string, 0, len(order))
	for _, id := range order {
		item := data.ByID[id].Name
		if item == "" {
			item = fmt.Sprintf("物品%d", id)
		}
		r := constructionRate(requested[id])
		if net, found := produced[id]; found && constructionRate(net) != r {
			r = "目标" + r + "-净产" + constructionRate(net)
		}
		names = append(names, item+"-"+r+"每分钟")
	}
	return cleanName(strings.Join(names, "＋"), 90)
}

// constructionRate 让文件名与施工说明采用相同的每分钟净产量精度。
func constructionRate(v float64) string {
	return strconv.FormatFloat(math.Round(v*10000)/10000, 'f', -1, 64)
}

// cleanName 保留中文星名，替换不能在 Windows 文件名里使用的字符。
func cleanName(name string, limit int) string {
	name = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || strings.ContainsRune(`<>:"/\|?*`, c) {
			return '－'
		}
		return c
	}, name)
	runes := []rune(name)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return strings.TrimRight(string(runes), ". ")
}

// addSheets 为同一几何布局的每个施工步骤写入原版游戏标题和锚点，预览和导出使用相同文本。
func (b *Bundle) addSheets(ctx context.Context, site *PlanetSheet, parts []ConstructionPart) error {
	return b.publishSheets(ctx, site, parts, true)
}

// publishSheets 逐张检查原版区域和光标，整颗星验证成功后才发布。
// 边界：任一分图不能共用零度落点时，丢弃本轮编码，全星使用原始图和原始落点。
func (b *Bundle) publishSheets(ctx context.Context, site *PlanetSheet, parts []ConstructionPart, tryOrigin bool) error {
	if math.IsNaN(site.Longitude) || math.IsInf(site.Longitude, 0) || math.IsNaN(site.Latitude) || math.Abs(site.Latitude) > 90 {
		return fmt.Errorf("%s 的施工原点经纬度无效", site.Name)
	}
	location := fmt.Sprintf("%s-%d", cleanName(site.Name, 20), site.ID)
	stationPeakMW := 0.0
	guide := guideFor(site, false, 0)
	var areas []blueprint.Area
	var offset blueprint.PointInt
	var primary int32
	codes := make([]string, len(parts))
	sheets := make([]BlueprintSheet, len(parts))
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		title := location
		if len(parts) > 1 {
			kind := "建筑"
			if part.Kind == "foundation" {
				kind = "地基"
			}
			title += fmt.Sprintf("-%02d%s", i+1, kind)
		}
		title += "-" + b.Report.ExportName
		doc, envelope, err := blueprint.ReadVerifiedEnvelope(part.Code)
		if err != nil {
			return err
		}
		if tryOrigin {
			pos, switches, ok := originCursor(site, &doc)
			if i == 0 {
				tryOrigin = ok
				if ok {
					guide = guideFor(site, true, switches)
					areas, primary, offset = doc.Areas, doc.PrimaryAreaIndex, pos
				}
			} else if !ok || pos != offset || switches != guide.Switches || primary != doc.PrimaryAreaIndex || !slices.Equal(areas, doc.Areas) {
				return b.publishSheets(ctx, site, parts, false)
			}
		}
		peak, err := planet.StationChargingMW(doc.Buildings)
		if err != nil {
			return err
		}
		stationPeakMW += peak
		stage := "整星施工"
		if part.Kind == "foundation" {
			stage = "先铺地基"
		} else if part.Kind == "buildings" {
			stage = "放置建筑"
		}
		// 重新生成施工说明，避免几何原点或上一次分图的提示成为第二个鼠标目标。
		description := fmt.Sprintf("%s\n第 %d/%d 张，%s。每张重新打开，按首行操作。\n%s / %s（%d） · 全线交付 %s。存档 %s（%d tick）。", guide.Instruction, i+1, len(parts), stage, site.Star, site.Name, site.ID, b.Report.ExportName, b.Report.SaveName, b.Report.Tick)
		var encoded blueprint.EncodeResult
		if tryOrigin && offset != doc.CursorOffset {
			doc.CursorOffset, doc.Name, doc.Description, doc.OriginalGzip = offset, title, description, nil
			encoded, err = blueprint.Encode(doc, doc.EnvelopeVersion)
			if err != nil {
				return b.publishSheets(ctx, site, parts, false)
			}
		} else {
			encoded, err = envelope.Rewrite(title, description)
		}
		if err != nil {
			return fmt.Errorf("%s 的蓝图标题核验失败：%w", title, err)
		}
		id := site.ID
		// 兼容整星预览入口：星球编号指向最后粘贴的建筑图，其余编号在本任务中唯一。
		if i != len(parts)-1 {
			id = -int64(b.Report.BlueprintCount + i + 1)
		}
		file := b.Report.ExportName + "/" + title + ".txt"
		sheets[i] = BlueprintSheet{ID: id, Name: title, File: file, Kind: part.Kind, Buildings: part.Buildings, FoundationCells: part.FoundationCells}
		codes[i] = encoded.Blueprint
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for i, s := range sheets {
		b.Codes[s.ID] = codes[i]
		site.File = s.File
	}
	for i := range site.MinePlacements {
		m := &site.MinePlacements[i]
		m.PositionText = mineLocationText(m.Longitude, m.Latitude)
	}
	site.Placement = &guide
	site.Sheets = append(site.Sheets, sheets...)
	b.Report.BlueprintCount += len(parts)
	b.recordStationCharging(site, stationPeakMW)
	return nil
}
