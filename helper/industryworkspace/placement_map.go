package industryworkspace

// 文件职责：从获选结果和同档快照提取定位需要的地表点。
// 使用：按星查询与离线施工说明共用模板。边界：不读取存档路径，不向页面发送地形网格或整座工厂。

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"math"
	"strings"

	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// placementPage 是自包含的定位图。模板引擎按 HTML 和脚本上下文分别转义存档名称及数据。
//
//go:embed placement_map.html
var placementPage string

// placementTemplate 在程序装载时解析静态页面，绘制脚本不需要网络或游戏接口。
var placementTemplate = template.Must(template.New("placement").Parse(placementPage))

// mapSite 为一颗星保留必要的地标。矿点编号只在本星内与实际矿机匹配。
type mapSite struct {
	Name      string           `json:"name"`      // 星系、星名及星号。
	Guide     PlacementGuide   `json:"guide"`     // 当前图纸的操作。
	Sheets    []BlueprintSheet `json:"sheets"`    // 同星施工次序。
	Miners    []MinePlacement  `json:"miners"`    // 已获选的实物采集设施。
	Veins     [][4]float64     `json:"veins"`     // 经度、纬度、采出物和本星矿点 ID。
	Landmarks [][3]float64     `json:"landmarks"` // 经度、纬度、已建建筑或待建建筑的负物品号。
}

// mapPoint 按原版球心坐标约定转换地表方向，忽略无方向的点。
func mapPoint(p galaxy.Vector) (float64, float64, bool) {
	v, err := geometry.WorldToSurface(geometry.WorldPoint{Frame: geometry.PlanetWorldFrame(), X: geometry.WorldLength(p.X), Y: geometry.WorldLength(p.Y), Z: geometry.WorldLength(p.Z)})
	return float64(v.Longitude) * 180 / math.Pi, float64(v.Latitude) * 180 / math.Pi, err == nil
}

// placementSite 读取已解析的当前星球，旧包无快照时仅保留记录中的矿机和原锚点。
func (b *Bundle) placementSite(ctx context.Context, p *PlanetSheet) (mapSite, error) {
	s := mapSite{Name: fmt.Sprintf("%s / %s（%d）", p.Star, p.Name, p.ID), Sheets: p.Sheets, Miners: p.MinePlacements, Guide: guideFor(p, false, 0)}
	if p.Placement != nil {
		s.Guide = *p.Placement
	}
	if b.snapshot == nil {
		return s, nil
	}
	detail, err := b.snapshot.PlanningPlanetDetail(ctx, p.ID)
	if err != nil {
		return s, err
	}
	for _, v := range detail.Veins {
		if v.IsDeepBuried() {
			continue
		}
		if x, y, ok := mapPoint(v.Position); ok {
			s.Veins = append(s.Veins, [4]float64{x, y, float64(v.ItemID), float64(v.ID)})
		}
	}
	// 在点击点周围保留约 65 米内的可见建筑。排除密集带段和分拣器，避免工厂淹没网格。
	lat, lon := s.Guide.Latitude*math.Pi/180, s.Guide.Longitude*math.Pi/180
	dx, dy, dz := math.Cos(lat)*math.Sin(lon), math.Sin(lat), -math.Cos(lat)*math.Cos(lon)
	for _, v := range detail.Buildings {
		if v.ItemID >= 2001 && v.ItemID <= 2014 {
			continue
		}
		a := v.Position
		dot := dx*a.X + dy*a.Y + dz*a.Z
		if dot <= 0 || dot*dot < 0.898*(a.X*a.X+a.Y*a.Y+a.Z*a.Z) {
			continue
		}
		if x, y, ok := mapPoint(a); ok {
			id := float64(v.ItemID)
			if v.Prebuild {
				id = -id
			}
			s.Landmarks = append(s.Landmarks, [3]float64{x, y, id})
		}
	}
	return s, ctx.Err()
}

// PlacementMap 返回指定施工星的离线页面，仅允许读取本次可导出的结果。
func (b *Bundle) PlacementMap(ctx context.Context, id int64) (string, error) {
	if id <= 0 || !b.Report.Exportable {
		return "", fmt.Errorf("当前没有可定位的施工图")
	}
	var page strings.Builder
	if err := b.writePlacementPage(ctx, &page, id, ""); err != nil {
		return "", err
	}
	return page.String(), nil
}

// writePlacementPage 生成同一份离线交互图。id 为零时写入整本书，单星只取对应星球的地标。
func (b *Bundle) writePlacementPage(ctx context.Context, w io.Writer, id int64, text string) error {
	var sites []mapSite
	names := map[int]string{}
	data, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		return err
	}
	for i := range b.Report.Planets {
		p := &b.Report.Planets[i]
		if id != 0 && p.ID != id {
			continue
		}
		site, err := b.placementSite(ctx, p)
		if err != nil {
			return err
		}
		for _, v := range site.Veins {
			item := int(v[2])
			names[item] = data.ByID[item].Name
		}
		for _, v := range site.Miners {
			names[v.ItemID] = data.ByID[v.ItemID].Name
			names[v.FacilityID] = data.ByID[v.FacilityID].Name
		}
		for _, v := range site.Landmarks {
			item := int(math.Abs(v[2]))
			names[item] = data.ByID[item].Name
		}
		sites = append(sites, site)
	}
	if len(sites) == 0 {
		return fmt.Errorf("未找到对应星球的施工位置")
	}
	// 原版每个纬圈使用自己的经向细格数，南北半球对称。
	var columns [251]int
	for i := range columns {
		n, err := geometry.LongitudeSegmentsAtGrid(i, geometry.Vanilla200)
		if err != nil {
			return err
		}
		columns[i] = 5 * n
	}
	return placementTemplate.Execute(w, struct {
		Name, Text string
		Sites      []mapSite
		Names      map[int]string
		Columns    [251]int
		// 下载入口只依据实际生成的表启用，不能由用户星名或警告文本伪造。
		HasRoutes, HasFeeds, HasTransfers bool
	}{b.Report.ExportName, text, sites, names, columns,
		text != "" && b.freight != nil && len(b.freight.rows) > 0,
		text != "" && b.freight != nil && len(b.freight.feeds) > 0,
		text != "" && b.freight != nil && len(b.freight.transfers) > 0})
}
