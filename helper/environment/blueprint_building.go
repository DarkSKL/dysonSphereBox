package environment

// 文件职责：解码各版本建筑记录及共用尾部字段。
// 使用：二进制主体按建筑数量依次调用。
// 边界：按原有前缀区分格式，读取失败立即停止，不跳过损坏字段。

import (
	"fmt"
)

// readBlueprintBuilding 读取单个建筑记录并分派到对应格式。
// 职责：根据游戏结构中的新版负前缀识别新格式，否则按旧版无前缀记录解析。
// 使用：readBlueprintBinary 循环调用。
// 边界：旧版记录的首个 int32 已经是 index，不再当作版本前缀拒绝。
func readBlueprintBuilding(reader *blueprintBinaryReader) (BlueprintBuilding, error) {
	firstWord, err := reader.readInt32()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	if firstWord == -100 {
		return readBlueprintBuildingV1WithPrefix(reader, firstWord)
	}
	if firstWord < -100 {
		return readBlueprintBuildingV2(reader, firstWord)
	}
	return readBlueprintBuildingLegacy(reader, firstWord)
}

// readBlueprintBuildingV2 读取带负数前缀的新版建筑记录。
// 职责：根据 itemId 条件读取传送带、分拣器扩展字段和新版通用字段。
// 使用：readBlueprintBuilding 在 firstWord <= -100 时调用。
// 边界：只处理当前已知新版结构，未来新增字段将留在尾部或由越界错误暴露。
func readBlueprintBuildingV2(reader *blueprintBinaryReader, num int32) (BlueprintBuilding, error) {
	index, err := reader.readInt32()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	itemID, err := reader.readInt16()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	modelIndex, err := reader.readInt16()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	areaIndex, err := reader.readInt8()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	localOffset, err := readBlueprintPointFloat(reader)
	if err != nil {
		return BlueprintBuilding{}, err
	}
	yaw, err := reader.readFloat32()
	if err != nil {
		return BlueprintBuilding{}, err
	}

	building := BlueprintBuilding{
		Num:         num,
		Index:       index,
		ItemID:      itemID,
		ItemName:    commonBlueprintItemNames[itemID],
		ModelIndex:  modelIndex,
		AreaIndex:   areaIndex,
		LocalOffset: localOffset,
		Yaw:         yaw,
	}

	if itemID > 2000 && itemID < 2010 {
		tilt, err := reader.readFloat32()
		if err != nil {
			return BlueprintBuilding{}, err
		}
		building.Tilt = &tilt
	} else if itemID > 2010 && itemID < 2020 {
		tilt, err := reader.readFloat32()
		if err != nil {
			return BlueprintBuilding{}, err
		}
		pitch, err := reader.readFloat32()
		if err != nil {
			return BlueprintBuilding{}, err
		}
		localOffset2, err := readBlueprintPointFloat(reader)
		if err != nil {
			return BlueprintBuilding{}, err
		}
		yaw2, err := reader.readFloat32()
		if err != nil {
			return BlueprintBuilding{}, err
		}
		tilt2, err := reader.readFloat32()
		if err != nil {
			return BlueprintBuilding{}, err
		}
		pitch2, err := reader.readFloat32()
		if err != nil {
			return BlueprintBuilding{}, err
		}
		building.Tilt = &tilt
		building.Pitch = &pitch
		building.LocalOffset2 = &localOffset2
		building.Yaw2 = &yaw2
		building.Tilt2 = &tilt2
		building.Pitch2 = &pitch2
	}

	// 仅 -102 及更新的建筑记录带有 content 字段；-101（v1）记录不包含 content。
	if err := readBlueprintBuildingCommon(reader, &building, num <= -102); err != nil {
		return BlueprintBuilding{}, err
	}
	return building, nil
}

// readBlueprintBuildingV1WithPrefix 读取带 -100 前缀的中间版建筑记录。
// 职责：兼容游戏早期带负前缀但仍使用旧版坐标顺序的建筑结构。
// 使用：readBlueprintBuilding 在 firstWord == -100 时调用。
// 边界：该结构没有新版文本内容字段，忽略旧版未知保留字段并保留 Num 供诊断。
func readBlueprintBuildingV1WithPrefix(reader *blueprintBinaryReader, num int32) (BlueprintBuilding, error) {
	index, err := reader.readInt32()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	areaIndex, err := reader.readInt8()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	localOffset, err := readBlueprintPointFloat(reader)
	if err != nil {
		return BlueprintBuilding{}, err
	}
	localOffset2, err := readBlueprintPointFloat(reader)
	if err != nil {
		return BlueprintBuilding{}, err
	}
	yaw, err := reader.readFloat32()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	yaw2, err := reader.readFloat32()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	if _, err := reader.readInt32(); err != nil {
		return BlueprintBuilding{}, err
	}
	itemID, err := reader.readInt16()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	modelIndex, err := reader.readInt16()
	if err != nil {
		return BlueprintBuilding{}, err
	}

	building := BlueprintBuilding{
		Num:          num,
		Index:        index,
		ItemID:       itemID,
		ItemName:     commonBlueprintItemNames[itemID],
		ModelIndex:   modelIndex,
		AreaIndex:    areaIndex,
		LocalOffset:  localOffset,
		Yaw:          yaw,
		LocalOffset2: &localOffset2,
		Yaw2:         &yaw2,
	}

	if err := readBlueprintBuildingCommon(reader, &building, false); err != nil {
		return BlueprintBuilding{}, err
	}
	return building, nil
}

// readBlueprintBuildingLegacy 读取没有新版负前缀的旧版建筑记录。
// 职责：兼容早期蓝图结构中以 index 直接开头的建筑记录，避免把 index=0 误判为不支持的前缀。
// 使用：readBlueprintBuilding 在 firstWord > -100 时调用。
// 边界：旧版记录没有 contentLength/content 字段，Content 保持空字符串；localOffset2/yaw2 按旧结构总是读取。
func readBlueprintBuildingLegacy(reader *blueprintBinaryReader, index int32) (BlueprintBuilding, error) {
	areaIndex, err := reader.readInt8()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	localOffset, err := readBlueprintPointFloat(reader)
	if err != nil {
		return BlueprintBuilding{}, err
	}
	localOffset2, err := readBlueprintPointFloat(reader)
	if err != nil {
		return BlueprintBuilding{}, err
	}
	yaw, err := reader.readFloat32()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	yaw2, err := reader.readFloat32()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	itemID, err := reader.readInt16()
	if err != nil {
		return BlueprintBuilding{}, err
	}
	modelIndex, err := reader.readInt16()
	if err != nil {
		return BlueprintBuilding{}, err
	}

	building := BlueprintBuilding{
		Num:          index,
		Index:        index,
		ItemID:       itemID,
		ItemName:     commonBlueprintItemNames[itemID],
		ModelIndex:   modelIndex,
		AreaIndex:    areaIndex,
		LocalOffset:  localOffset,
		Yaw:          yaw,
		LocalOffset2: &localOffset2,
		Yaw2:         &yaw2,
	}

	if err := readBlueprintBuildingCommon(reader, &building, false); err != nil {
		return BlueprintBuilding{}, err
	}
	return building, nil
}

// readBlueprintBuildingCommon 读取建筑通用字段。
// 职责：读取连接槽位、配方、过滤器、参数数组，并按版本决定是否读取 UTF-8 内容。
// 使用：新版和旧版建筑分支在扩展字段读取完成后调用。
// 边界：旧版记录没有 contentLength/content 字段；新版限制参数和内容长度不能为负，实际大小由 reader 越界检查兜底。
func readBlueprintBuildingCommon(reader *blueprintBinaryReader, building *BlueprintBuilding, hasContent bool) error {
	outputObjIdx, err := reader.readInt32()
	if err != nil {
		return err
	}
	inputObjIdx, err := reader.readInt32()
	if err != nil {
		return err
	}
	outputToSlot, err := reader.readInt8()
	if err != nil {
		return err
	}
	inputFromSlot, err := reader.readInt8()
	if err != nil {
		return err
	}
	outputFromSlot, err := reader.readInt8()
	if err != nil {
		return err
	}
	inputToSlot, err := reader.readInt8()
	if err != nil {
		return err
	}
	outputOffset, err := reader.readInt8()
	if err != nil {
		return err
	}
	inputOffset, err := reader.readInt8()
	if err != nil {
		return err
	}
	recipeID, err := reader.readInt16()
	if err != nil {
		return err
	}
	filterID, err := reader.readInt16()
	if err != nil {
		return err
	}
	parameterCount, err := reader.readInt16()
	if err != nil {
		return err
	}
	if parameterCount < 0 {
		return fmt.Errorf("建筑参数数量无效: %d", parameterCount)
	}
	if int(parameterCount)*4 > reader.remaining() {
		return fmt.Errorf("建筑参数数量超出剩余数据长度: %d", parameterCount)
	}
	parameters := make([]int32, 0, int(parameterCount))
	for index := 0; index < int(parameterCount); index++ {
		parameter, err := reader.readInt32()
		if err != nil {
			return err
		}
		parameters = append(parameters, parameter)
	}
	content := ""
	if hasContent {
		// 游戏 C# 端先写 content.Length（UTF-16 字符数），非零时再用 BinaryWriter.Write(string)
		// 写入 7-bit LEB128 UTF-8 字节长度前缀及 UTF-8 内容；含中文时两长度并不相等，需以 LEB128 字节数为准。
		declaredLength, err := reader.readInt32()
		if err != nil {
			return err
		}
		if declaredLength < 0 {
			return fmt.Errorf("建筑内容长度无效: %d", declaredLength)
		}
		if declaredLength > 0 {
			byteLength, err := reader.read7BitEncodedInt()
			if err != nil {
				return err
			}
			contentBytes, err := reader.readBytes(byteLength)
			if err != nil {
				return err
			}
			content = string(contentBytes)
		}
	}

	building.OutputObjIdx = outputObjIdx
	building.InputObjIdx = inputObjIdx
	building.OutputToSlot = outputToSlot
	building.InputFromSlot = inputFromSlot
	building.OutputFromSlot = outputFromSlot
	building.InputToSlot = inputToSlot
	building.OutputOffset = outputOffset
	building.InputOffset = inputOffset
	building.RecipeID = recipeID
	building.FilterID = filterID
	building.Parameters = parameters
	building.Content = content
	return nil
}
