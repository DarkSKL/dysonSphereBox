package planet

// 文件职责：装配有实际燃料路径的原版电厂；使用：逐球供电合同；边界：按未喷涂额定能力验证，机队及启动用电仍需实际配置。

import (
	"context"
	"fmt"
	"math"
	"strings"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// maxFuelBatchSize 职责：限定共用一条燃料带的机组数；使用：实装和最低负荷核算；边界：较窄场地或带速限制仍可缩小分组。
const maxFuelBatchSize = industryplan.FuelFeedMaxGenerators

// fuelBatchSiteRows 返回原位置走廊和多组燃料电厂放不下时使用的补充选址行。
func fuelBatchSiteRows(dense bool) []int {
	if !dense {
		return []int{0, 10, -10, 35, -35, 65, -65, 110, -110, 160, -160}
	}
	rows := make([]int, 0, 77)
	for y := 0; y <= 190; y += 5 {
		rows = append(rows, y)
		if y != 0 {
			rows = append(rows, -y)
		}
	}
	return rows
}

// fuelBatchSiteStart 将补充行的经格起点错开一个相位。原行同相位已经穷尽时跳过重试。
func fuelBatchSiteStart(row int, dense bool) (int, bool) {
	if !dense {
		return 0, true
	}
	y := max(row, -row)
	x := (y / 5) % 5
	if x == 0 {
		switch y {
		case 0, 10, 35, 65, 110, 160:
			return 0, false
		}
	}
	return x, true
}

// appendPower 职责：验证并落位按原版燃料工作的发电机；使用：有供电合同的星球；边界：整星失败时不交付部分电厂。
func appendPower(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, catalog *placement.Catalog) error {
	power := input.Plan.Power
	if power == nil {
		if err := appendTransit(ctx, req, input, actual, catalog); err != nil {
			return err
		}
		if err := appendCommissionedFleet(ctx, req, input, catalog, actual); err != nil {
			return err
		}
		factCatalog, err := facts.Load()
		if err != nil {
			return err
		}
		req.requiredGridMW = actualElectricalDemand(*req, input.Plan, factCatalog)
		if input.Options.Setting.NeedPower == nil || *input.Options.Setting.NeedPower {
			actual.Warnings = append(actual.Warnings, "当前规划需要玩家接入可用电网")
		}
		return nil
	}
	fail := func(message string) error {
		return &Error{PlanetID: req.PlanetID, Item: power.FuelItemID, Module: "燃料电厂", Code: "PLANET_POWER", Message: message}
	}
	if power.Count <= 0 || !(power.FuelRatePerMinute > 0) || !(power.PowerMW > 0) {
		return fail("供电合同缺少有效的设备数量、燃料供给或发电容量")
	}
	factCatalog, err := facts.Load()
	if err != nil {
		return err
	}
	generator, gok := factCatalog.Lookup(power.FacilityID)
	fuel, fok := factCatalog.Lookup(power.FuelItemID)
	if !gok || !fok {
		return fail("电厂或燃料无已核对的原版数据")
	}
	ratedMW, ratedFuel, err := fuelGeneratorRating(generator, fuel)
	if err != nil {
		return fail(err.Error())
	}
	if float64(power.Count)*ratedMW+1e-6 < power.PowerMW {
		return fail("发电设备额定容量低于逐星合同")
	}
	if power.FuelRatePerMinute+1e-6 < float64(power.Count)*ratedFuel {
		return fail(fmt.Sprintf("%s供给低于合同所列%s的额定消耗", fuel.Name, generator.Name))
	}
	sorterLevel := industryplan.FuelFeedSorterLevel(input.Options.Setting.InserterLv)
	perGenerator := power.FuelRatePerMinute / float64(power.Count)
	armCapacity, err := transport.InserterCapacityPerMinute(sorterLevel, 1)
	if err != nil || armCapacity+1e-6 < perGenerator {
		return fail(fmt.Sprintf("单台%s所需 %g 件%s/分钟超出选用的分拣器容量", generator.Name, perGenerator, fuel.Name))
	}
	beltCapacity, err := transport.BeltCapacityPerMinute(1)
	if err != nil || beltCapacity+1e-6 < perGenerator {
		return fail(fmt.Sprintf("单台%s所需 %g 件%s/分钟超出燃料输入带容量", generator.Name, perGenerator, fuel.Name))
	}
	remote := 0
	for _, p := range input.Plan.Ports {
		if p.ItemID == power.FuelItemID && p.Kind == "import" {
			remote = 2
			break
		}
	}
	batchLimit := industryplan.FuelFeedBatchLimit(perGenerator)
	jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
	var proofs *fuelBatchProofs
	if jobs != nil {
		proofs = &jobs.fuelProofs
	}
	shape := fuelBatchShape{facility: generator.ID, model: int(generator.ModelIndex), fuel: power.FuelItemID,
		sorter: sorterLevel, remote: remote, warpers: input.Options.Setting.RequestStationWarpers}
	firstFuelObject := len(req.Objects)
	occupied := req.siteOccupancy(catalog)
	candidates := fuelBatchBuilder{catalog: catalog, facility: generator}
	tower := Object{Building: blueprint.Building{ItemID: 2104, ModelIndex: 50}}
	towerRadius := groundRadius(catalog, tower.Building)
	var projection geometry.SurfaceProjection32
	startIndex := nextObjectIndex(req.Objects)
	gridStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	// 新机组只增加占用。各组大小独立保留原顺序的搜索前缀，缩组时仍会查较小组自己的可用空隙。
	var scanned [2][maxFuelBatchSize + 1]int
	gridRows := [2][]int{fuelBatchSiteRows(false)}
	allowExtra := power.Count > batchLimit
	for i := 0; i < power.Count; {
		if err := ctx.Err(); err != nil {
			return err
		}
		placed := 0
		// 优先共塔，整组无空位时缩小到单台；不因狭窄空隙放弃原有可用落点。
		for phase := range gridRows {
			if placed > 0 {
				break
			}
			if phase == 1 && !allowExtra {
				break
			}
			if gridRows[phase] == nil {
				gridRows[phase] = fuelBatchSiteRows(true)
			}
			for batch := min(batchLimit, power.Count-i); batch >= 1 && placed == 0; batch /= 2 {
				candidate := 0
				for _, y := range gridRows[phase] {
					latitude := float64(float32(y) * float32(gridStep))
					step, _ := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
					width := int(math.Round(2 * math.Pi / float64(step)))
					start, use := fuelBatchSiteStart(y, phase == 1)
					if !use {
						continue
					}
					for x := start; x < width-12; x += 5 {
						candidate++
						if candidate <= scanned[phase][batch] {
							continue
						}
						if err := ctx.Err(); err != nil {
							return err
						}
						scanned[phase][batch] = candidate
						p := Position{Latitude: latitude, Longitude: float64(x) * float64(step)}
						// 各组都以同一燃料塔起头。先排除塔位必撞的格点，余下候选仍逐件复核全组。
						tower.First, tower.Second = p, p
						if occupiedObject(&tower, towerRadius, occupied, &projection) {
							continue
						}
						shape.at, shape.step, shape.count = p, float64(step), batch
						layout, err := candidates.batch(startIndex, shape.at, shape.step, shape.count, int32(shape.fuel), shape.sorter, shape.remote, shape.warpers)
						if err != nil {
							return fail(err.Error())
						}
						if placementConflict(layout, occupied, catalog) || req.terrainConflict(layout, catalog) || req.siteOccupiedAfterPlacement(ctx, layout, occupied, catalog) {
							continue
						}
						valid := true
						for _, object := range layout {
							if object.Building.ItemID != int16(2010+sorterLevel) {
								continue
							}
							capacity, capacityErr := transport.InserterCapacityPerMinute(sorterLevel, int(object.Building.Parameters[0]))
							if capacityErr != nil || capacity+1e-6 < perGenerator {
								valid = false
								break
							}
						}
						if !valid {
							continue
						}
						if err := proofs.check(ctx, req.PlanetID, shape, layout); err != nil {
							if ctx.Err() != nil {
								return ctx.Err()
							}
							continue
						}
						req.Objects = candidates.accept(req.Objects, layout)
						req.localPorts = append(req.localPorts, build.BoundaryPort{BuildingIndex: int(layout[0].Building.Index),
							ItemID: power.FuelItemID, Kind: "external-input", RatePerMinute: float64(batch) * perGenerator})
						visitObjectOccupancy(layout, catalog, occupied.add)
						startIndex = nextObjectIndex(layout)
						placed = batch
						break
					}
					if placed != 0 {
						break
					}
				}
			}
		}
		if placed == 0 {
			available := installedPowerCapacity(*req, power, i, ratedMW)
			draw := actualElectricalDemand(*req, input.Plan, factCatalog)
			cause := fail(fmt.Sprintf("已有电站和存量占用后缺少第 %d 台%s和燃料输入带的空地", i+1, generator.Name))
			return &industryplan.PowerLoadError{RequiredMW: max(power.RequiredMW, draw), AvailableMW: &available,
				Err: &industryplan.PowerSiteError{FacilityID: power.FacilityID, Placed: i, Err: cause}}
		}
		i += placed
	}
	lastFuelObject := len(req.Objects)
	creditEnergyPorts(input.Plan, actual, power.FuelItemID, power.FuelRatePerMinute, true)
	if err := appendTransit(ctx, req, input, actual, catalog); err != nil {
		return err
	}
	if err := appendCommissionedFleet(ctx, req, input, catalog, actual); err != nil {
		return err
	}
	if err := connectPowerGrid(ctx, req, catalog, factCatalog); err != nil {
		return err
	}
	draw := actualElectricalDemand(*req, input.Plan, factCatalog)
	available := ratedMW * float64(power.Count)
	if draw > available+1e-6 && req.dronePowerMW > 0 && !input.Plan.MaterialQuote() {
		// 两端独立取最远会把互斥的货运重复算进峰值。逐塔配机及充电保持原上界。
		if upper := tightLocalDronePowerMW(req, input.Plan, actual, input.Options.DroneCargo); upper < req.dronePowerMW {
			req.dronePowerMW = upper
			draw = actualElectricalDemand(*req, input.Plan, factCatalog)
			for i, note := range actual.Warnings {
				if strings.HasPrefix(note, "本地无人机持续用电已预留 ") {
					if j := strings.Index(note, " MW（"); j >= 0 {
						actual.Warnings[i] = fmt.Sprintf("本地无人机持续用电已预留 %.3f", upper) + note[j:]
					}
				}
			}
		}
	}
	// 燃料模块自身的回执只报机组额定值。混合供电还须按已联网的实物计入其他电源，
	// 不得把计划总出力当作已装出力。外层 appendEnergy 仍会复核逐源台数和整星合同。
	fuelMW := available
	if draw > available+1e-6 && len(power.Sources) > 1 {
		placed := 0
		for _, object := range req.Objects[firstFuelObject:lastFuelObject] {
			if int(object.Building.ItemID) == power.FacilityID {
				placed++
			}
		}
		if placed != power.Count {
			return fail("已装燃料机组数量与供电合同不符")
		}
		available = installedPowerCapacity(*req, power, placed, ratedMW)
	}
	if draw > available+1e-6 {
		load := &industryplan.PowerLoadError{RequiredMW: draw, MeasuredLayout: true, Err: fail(fmt.Sprintf("实际已落位设施的持续额定负荷 %.3f MW 超出 %.3f MW，需增加电厂和燃料", draw, available))}
		industryplan.ObserveEarlyLayoutPower(ctx, load)
		return load
	}
	actual.Power = &industryplan.PowerPlan{FacilityID: power.FacilityID, FuelItemID: power.FuelItemID, Count: power.Count,
		PowerMW: fuelMW, FuelRatePerMinute: ratedFuel * float64(power.Count), RequiredMW: draw}
	actual.FuelFeedMW = actualElectricalDemand(Request{Objects: req.Objects[firstFuelObject:lastFuelObject]}, industryplan.PlanetPlan{}, factCatalog)
	actual.Warnings = append(actual.Warnings, fmt.Sprintf("%s已装配 %d 台，可供 %.3f MW，消耗%s %g 件/分钟。持续负荷见最终供电表，启动时需接电并配置物流机队。", generator.Name, power.Count, fuelMW, fuel.Name, ratedFuel*float64(power.Count)))
	return nil
}

// installedPowerCapacity 职责：按机组实装数量核算供电能力；使用：燃料机组空间反馈和混合供电负荷复核；边界：其他电源只计匹配模式的已落位实体，外接电网沿用玩家声明，部分电厂仍不作为成功蓝图交付。
func installedPowerCapacity(req Request, power *industryplan.PowerPlan, fuelCount int, ratedMW float64) float64 {
	available := float64(fuelCount)*ratedMW + power.ExternalGridMW
	type sourceKey struct{ facility, mode int }
	installed := map[sourceKey]int{}
	for _, object := range req.Objects {
		mode := 0
		if (object.Building.ItemID == 2209 || object.Building.ItemID == 2208) && len(object.Building.Parameters) > 0 {
			mode = int(object.Building.Parameters[0])
		}
		installed[sourceKey{int(object.Building.ItemID), mode}]++
	}
	for _, source := range power.Sources {
		if source.FacilityID == power.FacilityID || !(source.PowerMW > 0) || math.IsInf(source.PowerMW, 0) || source.Count <= 0 {
			continue
		}
		// 只计入已签约的持续电源。光子模式、充电端、蓄电器以及未核燃料的其他机组均不抵扣。
		mode := 0
		switch source.FacilityID {
		case 2203, 2205, 2208, 2213:
			if source.Mode != "" {
				continue
			}
		case 2209:
			if source.Mode != "discharge" {
				continue
			}
			mode = -1
		default:
			continue
		}
		key := sourceKey{source.FacilityID, mode}
		count := min(installed[key], source.Count)
		available += source.PowerMW * float64(count) / float64(source.Count)
		installed[key] -= count
	}
	return available
}

// isFuelPowerSource 职责：识别共用固体燃料模块的设备；使用：供电布局和额定值校验；边界：地形电源及储能走各自的装配。
func isFuelPowerSource(facility int) bool {
	return facility == 2204 || facility == 2210 || facility == 2211
}

// fuelPowerSource 职责：取混合合同中的燃料模块；使用：装配和负荷下限；边界：沿用最后一个燃料电源的既有约定。
func fuelPowerSource(power *industryplan.PowerPlan) *industryplan.PowerSource {
	for i := len(power.Sources) - 1; i >= 0; i-- {
		if isFuelPowerSource(power.Sources[i].FacilityID) {
			return &power.Sources[i]
		}
	}
	return nil
}

// fuelGeneratorRating 职责：核对燃料类别并换算电厂额定；使用：燃料模块与供给校验；边界：只覆盖原版燃料电厂和未喷涂燃料，金色燃料棒按游戏规则翻倍功率。
func fuelGeneratorRating(generator, fuel facts.Item) (ratedMW, ratedFuel float64, err error) {
	if !isFuelPowerSource(generator.ID) {
		return 0, 0, fmt.Errorf("燃料电厂模块不支持所选发电设施")
	}
	power := generator.Power
	if !generator.PowerKnown || power == nil || !power.Generator || power.Generation <= 0 || power.FuelUse <= 0 || fuel.HeatValue <= 0 || power.FuelMask&fuel.FuelType == 0 {
		return 0, 0, fmt.Errorf("所选燃料与电厂的原版燃料类别或额定数据不匹配")
	}
	factor := 1.0
	if generator.ID == 2210 && fuel.ID == 1804 {
		factor = 2
	}
	return float64(power.Generation) * .00006 * factor, float64(power.FuelUse) * 3600 * factor / float64(fuel.HeatValue), nil
}

// actualElectricalDemand 从落位实体重算持续耗电，制造采用含喷涂的额定负荷，物流塔的充电上限在冻结图纸时单独统计。
func actualElectricalDemand(req Request, plan industryplan.PlanetPlan, catalog *facts.Catalog) float64 {
	draw := req.dronePowerMW + plan.OutboundVesselMW
	for _, production := range plan.Plan.Productions {
		if production.Capacity == nil {
			draw += production.PowerMW
		} else {
			draw += production.Capacity.PowerMW
		}
	}
	for _, object := range req.Objects {
		b := object.Building
		if b.RecipeID > 0 {
			continue
		}
		fact, ok := catalog.Lookup(int(b.ItemID))
		if !ok || fact.Power == nil {
			continue
		}
		rate := float64(fact.Power.Work) * .00006
		switch b.ItemID {
		case 2103, 2104:
			// 原版 SetPCState 满电仍取待机功率；InternalTickLocal 每 tick 扣除对应的 1000 J。
			draw += float64(fact.Power.Idle) * .00006
		case 2209:
			if len(b.Parameters) > 0 && b.Parameters[0] == 1 {
				draw += float64(fact.Power.ExchangeEnergyPerTick) * .00006
			}
		case 2316:
			multiplier := float64(b.Parameters[329]) / 10000
			draw += rate * multiplier * multiplier
		default:
			draw += rate
		}
	}
	return draw
}

// thermalBlock 职责：保留既有火电模块入口；使用：原有布局回归；边界：目录失败返回空模块，正式装配使用可返回错误的fuelBlock。
func thermalBlock(index int32, start Position, step float64, fuel int32, sorterLevel, remote int, warpers bool) []Object {
	factCatalog, err := facts.Load()
	if err != nil {
		return nil
	}
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return nil
	}
	generator, _ := factCatalog.Lookup(2204)
	objects, _ := fuelBlock(index, start, step, generator, fuel, sorterLevel, remote, warpers, catalog)
	return objects
}

// fuelBatchBuilder 职责：在同一轮逐格选址中复用端口、候选对象和带点缓冲。
// 使用：每次 batch 返回的对象只借用至下一次试摆。边界：同一工地、同一机型，成功必须先由 accept 收走。
type fuelBatchBuilder struct {
	catalog     *placement.Catalog
	facility    facts.Item
	ports       *placement.PrefabGeometry
	objects     []Object
	points      []Position
	towerParams []int32
}

// begin 先写共用塔。其余对象按本轮编号逐个覆盖，分拣器和带首仍各有自己的参数。
func (b *fuelBatchBuilder) begin(index int32, start Position, fuel int32, remote int, warpers bool, size int) []Object {
	if cap(b.objects) < size {
		b.objects = make([]Object, 1, size)
	}
	tower := stationObjectWithParams(index, start, int(fuel), 2, remote, warpers, b.towerParams)
	b.towerParams = tower.Building.Parameters
	b.towerParams[192+10*4], b.towerParams[193+10*4] = 1, 1
	b.objects[0] = tower
	return b.objects[:1]
}

// accept 将入选实体复制进工地并转交整张塔参数，后续选址只能重用对象外层切片。
func (b *fuelBatchBuilder) accept(dst, layout []Object) []Object {
	b.towerParams = nil
	return append(dst, layout...)
}

// fuelBlock 生成独立持有的单台燃料机组。
func fuelBlock(index int32, start Position, step float64, facility facts.Item, fuel int32, sorterLevel, remote int, warpers bool, catalog *placement.Catalog) ([]Object, error) {
	return fuelBatch(index, start, step, 1, facility, fuel, sorterLevel, remote, warpers, catalog)
}

// single 职责：生成燃料塔、输入带、分拣器和电厂原版实体；使用：远离存量的同纬带；边界：零度电厂取朝西居中的真实插口，不代用火电几何。
func (builder *fuelBatchBuilder) single(index int32, start Position, step float64, fuel int32, sorterLevel, remote int, warpers bool) ([]Object, error) {
	facility, ports := builder.facility, builder.ports
	intakeSlot := -1
	for i, pose := range ports.SlotPoses {
		if pose.Position[0] < 0 && math.Abs(float64(pose.Position[2])) < 1e-6 {
			intakeSlot = i
			break
		}
	}
	if intakeSlot < 0 {
		return nil, fmt.Errorf("%s缺少已核对的朝西燃料插口", facility.Name)
	}
	offset := func(x float64) Position {
		p := start
		p.Longitude += x * step
		return p
	}
	object := func(b blueprint.Building, a, z Position) Object {
		return Object{Building: b, First: a, Second: z, Item: int(fuel), Module: "燃料电厂"}
	}
	result := builder.begin(index, start, fuel, remote, warpers, 12)
	genIndex := index + 1
	generator := object(blueprint.Building{Index: genIndex, ItemID: int16(facility.ID), ModelIndex: int16(facility.ModelIndex), InputObjIdx: -1, OutputObjIdx: -1}, offset(12), offset(12))
	result = append(result, generator)
	var lastBelt int32
	for cell := 2; cell <= 9; cell++ {
		beltIndex := index + int32(len(result))
		belt := blueprint.Building{Index: beltIndex, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: beltIndex + 1, InputToSlot: 1, Yaw: 90}
		pos := offset(float64(cell))
		if cell == 2 {
			belt.InputObjIdx, belt.InputFromSlot = index, 10
			belt.Parameters = []int32{fuel, 0}
			pos = offset(2 - .1464)
		}
		if cell == 9 {
			belt.OutputObjIdx = -1
		}
		result = append(result, object(belt, pos, pos))
		lastBelt = beltIndex
	}
	model := int16(40 + sorterLevel)
	if sorterLevel == 4 {
		model = 483
	}
	from := offset(9)
	to, err := fuelIntakePosition(generator.First, ports.SlotPoses[intakeSlot])
	if err != nil {
		return nil, err
	}
	arm := blueprint.Building{Index: lastBelt + 1, ItemID: int16(2010 + sorterLevel), ModelIndex: model, Yaw: 90, Yaw2: 90,
		InputObjIdx: lastBelt, InputFromSlot: -1, OutputObjIdx: genIndex, OutputToSlot: int8(intakeSlot), InputToSlot: 1, FilterID: int16(fuel), Parameters: []int32{1}}
	result = append(result, object(arm, from, to))
	pole := offset(6)
	pole.Latitude += 3 * step
	result = append(result, object(blueprint.Building{Index: lastBelt + 2, ItemID: 2201, ModelIndex: 44, InputObjIdx: -1, OutputObjIdx: -1}, pole, pole))
	return result, nil
}

// fuelBatch 职责：让同燃料电厂共用一座塔和连续带路；使用：最多八台的两列机组；边界：各台保持独立分拣器，单台沿用已验证模块，吞吐由装配入口核对。
func fuelBatch(index int32, start Position, step float64, count int, facility facts.Item, fuel int32, sorterLevel, remote int, warpers bool, catalog *placement.Catalog) ([]Object, error) {
	builder := fuelBatchBuilder{catalog: catalog, facility: facility}
	return builder.batch(index, start, step, count, fuel, sorterLevel, remote, warpers)
}

// batch 按原顺序生成整个候选，独立几何检查、地形、塔距和吞吐核算仍由选址流程逐项执行。
func (builder *fuelBatchBuilder) batch(index int32, start Position, step float64, count int, fuel int32, sorterLevel, remote int, warpers bool) ([]Object, error) {
	if count < 1 || count > maxFuelBatchSize {
		return nil, fmt.Errorf("共享燃料模块须包含一至八台电厂")
	}
	facility := builder.facility
	if builder.ports == nil {
		ports, err := builder.catalog.Geometry(int16(facility.ID), int16(facility.ModelIndex))
		if err != nil {
			return nil, err
		}
		builder.ports = &ports
	}
	if count == 1 {
		return builder.single(index, start, step, fuel, sorterLevel, remote, warpers)
	}
	ports := builder.ports
	slots := [2]int{-1, -1}
	for i, pose := range ports.SlotPoses {
		if math.Abs(float64(pose.Position[2])) > 1e-6 {
			continue
		}
		if pose.Position[0] < 0 {
			slots[0] = i
		} else if pose.Position[0] > 0 {
			slots[1] = i
		}
	}
	if slots[0] < 0 || slots[1] < 0 {
		return nil, fmt.Errorf("%s缺少已核对的东西燃料插口", facility.Name)
	}
	latitudeStep, err := geometry.LatitudeStep32(geometry.Vanilla200)
	if err != nil {
		return nil, err
	}
	direction := 1.0
	if start.Latitude < 0 {
		direction = -1
	}
	offset := func(x, row float64) Position {
		return Position{Longitude: start.Longitude + x*step, Latitude: start.Latitude + direction*row*float64(latitudeStep), Height: start.Height}
	}
	object := func(b blueprint.Building, a, z Position) Object {
		return Object{Building: b, First: a, Second: z, Item: int(fuel), Module: "燃料电厂"}
	}
	// 共用一条燃料带的两台电厂各取一格，避免两把分拣器的原版取料碰撞体重合。
	generatorRow := func(i int) int { return 8 + 8*(i/2) + i%2 }
	lastRow := generatorRow(count - 1)
	beltCount := 8 + lastRow
	objects := builder.begin(index, start, fuel, remote, warpers, 1+2*count+beltCount)
	for i := 0; i < count; i++ {
		sign := 1.0
		if i%2 != 0 {
			sign = -1
		}
		slot := ports.SlotPoses[slots[i%2]]
		row := float64(generatorRow(i))
		latitude := offset(9, row).Latitude
		width := 200 * math.Cos(latitude) * step
		gap := math.Ceil((math.Abs(float64(slot.Position[0])) + 2.4) / width)
		if facility.ID == 2204 && sorterLevel == 1 {
			// 火电东西插口不对称。按该行实际经格让两侧各跨 1.2 格，处于一级爪单格范围中间。
			rowStep, err := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
			if err != nil {
				return nil, err
			}
			gap = math.Abs(float64(slot.Position[0]))/width + 1.2*float64(rowStep)/step
		}
		p := offset(9+sign*gap, row)
		objects = append(objects, object(blueprint.Building{Index: index + int32(len(objects)), ItemID: int16(facility.ID), ModelIndex: int16(facility.ModelIndex), InputObjIdx: -1, OutputObjIdx: -1}, p, p))
	}
	if cap(builder.points) < beltCount {
		builder.points = make([]Position, 0, beltCount)
	}
	points := append(builder.points[:0], offset(2-.1464, 0))
	for x := 3; x <= 9; x++ {
		points = append(points, offset(float64(x), 0))
	}
	for row := 1; row <= lastRow; row++ {
		points = append(points, offset(9, float64(row)))
	}
	firstBelt := index + int32(len(objects))
	for i, p := range points {
		idx := firstBelt + int32(i)
		b := blueprint.Building{Index: idx, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: idx + 1, InputToSlot: 1}
		if i == 0 {
			b.InputObjIdx, b.InputFromSlot, b.Parameters = index, 10, []int32{fuel, 0}
		}
		if i == len(points)-1 {
			b.OutputObjIdx = -1
		}
		from, to := p, p
		if i+1 < len(points) {
			to = points[i+1]
		} else {
			from = points[i-1]
		}
		b.Yaw = float32(math.Atan2((to.Longitude-from.Longitude)*math.Cos(p.Latitude), to.Latitude-from.Latitude) * 180 / math.Pi)
		b.Yaw2 = b.Yaw
		objects = append(objects, object(b, p, p))
	}
	model := int16(40 + sorterLevel)
	if sorterLevel == 4 {
		model = 483
	}
	for i := 0; i < count; i++ {
		generator := objects[1+i]
		slot := slots[i%2]
		to, err := fuelIntakePosition(generator.First, ports.SlotPoses[slot])
		if err != nil {
			return nil, err
		}
		row := generatorRow(i)
		yaw := float32(90)
		if i%2 != 0 {
			yaw = -90
		}
		from := offset(9, float64(row))
		center, _ := world(generator.First)
		first, _ := world(from)
		second, _ := world(to)
		across, err := geometry.SegmentsAcross32(center, first, second)
		if err != nil {
			return nil, err
		}
		span := int32(math.RoundToEven(float64(max(float32(1), min(float32(3), float32(across))))))
		b := blueprint.Building{Index: index + int32(len(objects)), ItemID: int16(2010 + sorterLevel), ModelIndex: model, Yaw: yaw, Yaw2: yaw,
			InputObjIdx: firstBelt + int32(7+row), InputFromSlot: -1, OutputObjIdx: generator.Building.Index, OutputToSlot: int8(slot), InputToSlot: 1, FilterID: int16(fuel), Parameters: []int32{span}}
		objects = append(objects, object(b, from, to))
	}
	return objects, nil
}

// fuelIntakePosition 职责：把东西插口的横向与高度偏移投到球面；使用：零度燃料电厂分拣器终点；边界：调用方已选择局部z为零的插口。
func fuelIntakePosition(center Position, slot placement.Pose) (Position, error) {
	point, err := world(center)
	if err != nil {
		return Position{}, err
	}
	x, y := float64(slot.Position[0]), float64(slot.Position[1])
	sinLon, cosLon := math.Sincos(center.Longitude)
	sinLat, cosLat := math.Sincos(center.Latitude)
	point.X += geometry.WorldLength(x*cosLon + y*cosLat*sinLon)
	point.Y += geometry.WorldLength(y * sinLat)
	point.Z += geometry.WorldLength(x*sinLon - y*cosLat*cosLon)
	position, err := geometry.WorldToSurface(point)
	if err != nil {
		return Position{}, err
	}
	return Position{Longitude: float64(position.Longitude), Latitude: float64(position.Latitude), Height: float64(position.Height)}, nil
}
