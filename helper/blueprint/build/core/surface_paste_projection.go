package build

// 文件职责：在固定行星、区域和锚点下共享一次父链解析与粘贴投影框架。
// 使用：完整图纸、补电域和原生臂端点采用同一公式；边界：不跨锚点保存，逐点执行原有框架、坐标合法性与浮点精度检查。

import (
	"fmt"

	"DysonSphereBox/helper/blueprint"
	buildgeometry "DysonSphereBox/helper/blueprint/build/geometry"
)

// pasteAreaFrame 职责：保存当前区域的解析进度与坐标框架；使用：父链先解，首个点按需创建；边界：无记录的区域不额外执行首点检查。
type pasteAreaFrame struct {
	// origin 职责：缓存本区域原生起点；使用：子区域和落点共用；边界：保持原 float32 计算次序。
	origin surfaceAreaOrigin
	// resolved 职责：标记父链是否已解析；使用：避免重复回溯；边界：不代表实体已经验证。
	resolved bool
	// frame 职责：保存首次引用时建立的框架；使用：逐点调用 Project32；边界：不适用于原生极区零经度特例。
	frame buildgeometry.SurfaceFrame
}

// pasteProjection 职责：绑定单次只读区域转换；使用：单线程、固定落点内共用；边界：初始化失败时不发布，外层如切换锚点须新建。
type pasteProjection struct {
	// planar 职责：沿用切平面入口；使用：独立规则；边界：只接受区域零。
	planar bool
	// latitudeStep 职责：记录本行星的 32 位纬步；使用：区域投影；边界：目前只允许 200 分段。
	latitudeStep buildgeometry.Radians
	// areas 职责：保存本次私有的区域数据；使用：按原始索引访问；边界：和锚点共同失效。
	areas []pasteAreaFrame
}

// init 职责：检查并解析全部区域父链；使用：提供本次独占的暂存或 nil；边界：保持空区域、非收敛父链和网格错误次序。
func (p *pasteProjection) init(encoding *surfaceEncoding, storage []pasteAreaFrame) error {
	*p = pasteProjection{}
	if encoding == nil || !encoding.planar && encoding.plan == nil {
		return &blueprint.Error{Code: "GEN_E_SURFACE_UNVERIFIED", Message: "缺少坐标映射方案"}
	}
	if encoding.planar {
		p.planar = true
		return nil
	}
	if encoding.plan.GridSegment != 200 {
		return &blueprint.Error{Code: "GEN_E_SURFACE_UNVERIFIED", Message: "当前游戏坐标验证仅覆盖原版 200 分段行星"}
	}
	latitudeRadians, err := buildgeometry.LatitudeStep32(buildgeometry.Vanilla200)
	if err != nil {
		return err
	}
	latitudeStep := float32(latitudeRadians)
	n := len(encoding.areas)
	if n > cap(storage) {
		storage = make([]pasteAreaFrame, n)
	} else {
		clear(storage[:n])
	}
	entries := storage[:n]
	var resolve func(int) error
	resolve = func(index int) error {
		if index < 0 || index >= len(entries) {
			return &blueprint.Error{Code: "GEN_E_SURFACE", Message: "区域父索引无效"}
		}
		if entries[index].resolved {
			return nil
		}
		area := encoding.areas[index]
		if index == encoding.plan.PrimaryAreaIndex {
			entries[index].origin.latitude = float32(encoding.plan.AnchorLatitudeGrid) * latitudeStep
		} else {
			parent := int(area.ParentIndex)
			if parent == index || parent < 0 || parent >= len(entries) || absInt(parent-encoding.plan.PrimaryAreaIndex) >= absInt(index-encoding.plan.PrimaryAreaIndex) {
				return &blueprint.Error{Code: "GEN_E_SURFACE", Message: "区域父链未朝主区域收敛"}
			}
			if err := resolve(parent); err != nil {
				return err
			}
			latitude := entries[parent].origin.latitude + float32(area.AnchorLocalOffsetY)*latitudeStep
			parentRadians, err := buildgeometry.PasteLongitudeStep32(buildgeometry.Radians(entries[parent].origin.latitude), buildgeometry.Vanilla200)
			if err != nil {
				return err
			}
			childRadians, err := buildgeometry.PasteLongitudeStep32(buildgeometry.Radians(latitude), buildgeometry.Vanilla200)
			if err != nil {
				return err
			}
			parentStep, childStep := float32(parentRadians), float32(childRadians)
			entries[index].origin = surfaceAreaOrigin{longitude: entries[parent].origin.longitude + float32(area.TropicAnchor)*parentStep - float32(area.AnchorLocalOffsetX)*childStep, latitude: latitude}
		}
		entries[index].resolved = true
		return nil
	}
	for i := range entries {
		if err := resolve(i); err != nil {
			return err
		}
	}

	p.areas, p.latitudeStep = entries, latitudeRadians
	return nil
}

// at 职责：精确换算一个指定区域内的第一或第二端点；使用：调用方传入原始 float32 字段；边界：不通过截断或近似纬度规避错误。
func (p *pasteProjection) at(areaIndex int8, offset blueprint.Point) (vector, error) {
	if p.planar {
		if areaIndex != 0 {
			return vector{}, &blueprint.Error{Code: "GEN_E_SURFACE_UNVERIFIED", Message: "切平面规则适配不支持未经球面映射的多 Area"}
		}
		world, err := planarWorldPoint(vector{float64(offset.X), float64(offset.Y), float64(offset.Z)}, buildgeometry.BaseLift)
		if err != nil {
			return vector{}, &blueprint.Error{Code: "GEN_E_SURFACE", Message: err.Error()}
		}
		return vector{world[0], world[1], world[2]}, nil
	}
	area := int(areaIndex)
	if area < 0 || area >= len(p.areas) {
		return vector{}, &blueprint.Error{Code: "GEN_E_SURFACE", Message: "建筑区域索引无效"}
	}
	frame := &p.areas[area].frame
	if frame.Grid.ID == "" {
		origin := p.areas[area].origin
		step, err := buildgeometry.PasteLongitudeStep32(buildgeometry.Radians(origin.latitude), buildgeometry.Vanilla200)
		if err != nil {
			return vector{}, &blueprint.Error{Code: "GEN_E_SURFACE", Message: err.Error()}
		}
		*frame = buildgeometry.SurfaceFrame{
			Grid:          buildgeometry.Frame{Planet: buildgeometry.Vanilla200, ID: fmt.Sprintf("area/%d", area), Space: buildgeometry.SurfaceGrid},
			Origin:        buildgeometry.SurfacePosition{Frame: buildgeometry.PlanetWorldFrame(), Longitude: buildgeometry.Radians(origin.longitude), Latitude: buildgeometry.Radians(origin.latitude)},
			LongitudeStep: step,
			LatitudeStep:  p.latitudeStep,
		}
	}
	world, err := frame.Project32(buildgeometry.GridPoint{Frame: frame.Grid, East: buildgeometry.GridLength(offset.X), North: buildgeometry.GridLength(offset.Y), Height: buildgeometry.HeightLayers(offset.Z)})
	if err != nil {
		return vector{}, &blueprint.Error{Code: "GEN_E_SURFACE", Message: err.Error()}
	}

	return vector{float64(world.X), float64(world.Y), float64(world.Z)}, nil
}

// fixedPastePoint 职责：在同一只读采样区间中延迟建立坐标框架；使用：补电与端点求解各自持有实例；边界：非固定编码请使用整批转换。
func fixedPastePoint(scope **pasteProjection, encoding *surfaceEncoding, area int8, point blueprint.Point) (vector, error) {
	if *scope == nil {
		p := new(pasteProjection)
		if err := p.init(encoding, nil); err != nil {
			return vector{}, err
		}
		*scope = p
	}
	return (*scope).at(area, point)
}
