package agent

// 文件职责：将 MCP 蓝图参数转换为工作台量化和布局请求；使用：蓝图工具处理器；边界：校验显式参数，沿用工作台默认值。

import (
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
	"fmt"
)

// optionInt 读取可选整数并验证范围；使用：MCP 参数转换；边界：显式零值不会被当成缺省。
func optionInt(value *int, fallback, minValue, maxValue int, name string) (int, error) {
	if value == nil {
		return fallback, nil
	}
	if *value < minValue || *value > maxValue {
		return 0, fmt.Errorf("%s 必须为 %d 到 %d", name, minValue, maxValue)
	}
	return *value, nil
}

// applyProductionOptions 将设施档位和喷涂偏好应用到原版配方；使用：求解前；边界：不支持指定喷涂的配方保持不喷涂。
func applyProductionOptions(request *quant.Request, dataset *quant.Dataset, input solveProductionArgs) error {
	levels := map[int]int{}
	for _, option := range []struct {
		recipeType int
		value      *int
		max        int
		name       string
	}{
		{1, input.SmelterLevel, 3, "smelterLevel"}, {4, input.AssemblerLevel, 4, "assemblerLevel"},
		{15, input.LabLevel, 2, "labLevel"}, {2, input.ChemicalLevel, 2, "chemicalLevel"},
	} {
		level, err := optionInt(option.value, 1, 1, option.max, option.name)
		if err != nil {
			return err
		}
		levels[option.recipeType] = level - 1
	}
	layers, err := optionInt(input.MaxLays, 3, 1, 15, "maxLays")
	if err != nil {
		return err
	}
	mode, err := optionInt(input.ProductionMode, 0, 0, 2, "productionMode")
	if err != nil {
		return err
	}
	defaultPoints := 0
	if mode != 0 {
		defaultPoints = 4
	}
	points, err := optionInt(input.IncreasePoints, defaultPoints, 0, 4, "increasePoints")
	if err != nil {
		return err
	}
	if (mode == 0 && points != 0) || (mode != 0 && points != 1 && points != 2 && points != 4) {
		return fmt.Errorf("不喷涂时 increasePoints 必须为 0；加速或额外产出时必须为 1、2 或 4")
	}
	request.Settings.StackResearchLab = float64(layers)
	for index, recipe := range dataset.Recipes {
		scheme := &request.Scheme.SchemeForRecipe[index]
		if level, ok := levels[recipe.Type]; ok && level < len(recipe.Factories) {
			scheme.Building = level
		}
		if recipe.Proliferator&mode != 0 {
			scheme.ProductionMode = mode
			scheme.IncreasePoints = points
		}
	}
	return nil
}

// generationOptions 整理可见布局参数；使用：创建任务前；边界：不允许模式不适用的显式配置，研究站层数继承可信求解快照。
func generationOptions(input startBlueprintGenerationArgs, mode int, density string, maxLays int) (build.Setting, *build.SurfaceLayout, error) {
	setting := defaultBlueprintSetting()
	surface := defaultBlueprintSurface(density)
	setting.MaxLays = maxLays
	for _, option := range []struct {
		value              *int
		target             *int
		fallback, min, max int
		name               string
	}{
		{input.BeltLv, &setting.BeltLv, 1, 1, 3, "beltLv"},
		{input.InserterLv, &setting.InserterLv, 1, 1, 4, "inserterLv"},
		{input.StationInputPilerLevel, &setting.StationInputPilerLevel, 1, 1, 4, "stationInputPilerLevel"},
		{input.MaxMachineInALine, &setting.MaxMachineInALine, 0, 1, 200, "maxMachineInALine"},
		{input.MergeType, &setting.MergeType, 0, 1, 2, "mergeType"},
	} {
		value, err := optionInt(option.value, option.fallback, option.min, option.max, option.name)
		if err != nil {
			return setting, nil, err
		}
		*option.target = value
	}
	if input.BlockWidthLimit != nil {
		width, err := optionInt(input.BlockWidthLimit, 50, 10, 500, "blockWidthLimit")
		if err != nil {
			return setting, nil, err
		}
		setting.BlockWidthLimit = float64(width)
	}
	if input.NeedPower != nil {
		setting.NeedPower = input.NeedPower
	}
	setting.EnableFlowMonitor = input.EnableFlowMonitor
	setting.EnableIntermediateBuffer = input.EnableIntermediateBuffer
	setting.RequestStationWarpers = input.RequestStationWarpers
	if mode != 4 && input.RequestStationWarpers {
		return setting, nil, fmt.Errorf("请求翘曲器仅适用于星际物流塔 mode=4")
	}
	if mode != 3 && mode != 4 && setting.StationInputPilerLevel > 1 {
		return setting, nil, fmt.Errorf("物流站输出层数仅适用于 mode=3 或 4")
	}
	if setting.StationInputPilerLevel == 1 {
		setting.StationInputPilerLevel = 0
	}
	if density == "dense" {
		if input.SurfaceMode != "" && input.SurfaceMode != "explicitTropic" {
			return setting, nil, fmt.Errorf("超密度布局使用 explicitTropic 球面策略")
		}
		if input.LatitudeZone != "" {
			valid := false
			for _, option := range build.DensityLatitudeOptions() {
				if option.Value == input.LatitudeZone {
					valid = true
					break
				}
			}
			if !valid {
				return setting, nil, fmt.Errorf("未知建造纬带 latitudeZone：%s", input.LatitudeZone)
			}
			surface.LatitudeZone = input.LatitudeZone
		}
	} else {
		if input.LatitudeZone != "" {
			return setting, nil, fmt.Errorf("latitudeZone 仅适用于超密度布局")
		}
		if input.SurfaceMode != "" {
			if input.SurfaceMode != "planar" && input.SurfaceMode != "autoTropic" {
				return setting, nil, fmt.Errorf("普通布局 surfaceMode 只能为 planar 或 autoTropic")
			}
			surface.Mode = input.SurfaceMode
		}
	}
	if input.ExpandAdjacent != nil {
		surface.ExpandAdjacent = *input.ExpandAdjacent
	}
	if surface.Mode != "planar" && (input.MaxMachineInALine != nil || input.BlockWidthLimit != nil || input.MergeType != nil) {
		return setting, nil, fmt.Errorf("单列机器、街区宽度及排列方式仅适用于普通旧平面模式")
	}
	_, err := build.NormalizeSetting(setting)
	if err != nil {
		return setting, nil, err
	}
	surface, err = build.NormalizeSurfaceLayout(surface)
	return setting, surface, err
}
