package environment

// 文件职责：解码蓝图二进制主体、区域及基础数值。
// 使用：蓝图解析入口传入解压后的数据流。
// 边界：保持原读取顺序与越界校验，不解析单条建筑的版本分支。

import (
	"encoding/binary"
	"fmt"
	"math"
)

// readBlueprintBinary 读取解压后的蓝图二进制结构。
// 职责：按小端序读取头部、区域和多版本建筑记录。
// 使用：ParseBlueprintCode 调用。
// 边界：越界读取会返回错误，尾部未知字节由上层记录为 TrailingBytes。
func readBlueprintBinary(reader *blueprintBinaryReader) (BlueprintBinary, error) {
	version, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	cursorOffsetX, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	cursorOffsetY, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	cursorTargetArea, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	dragBoxSizeX, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	dragBoxSizeY, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	primaryAreaIdx, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	areaCount, err := reader.readUInt8()
	if err != nil {
		return BlueprintBinary{}, err
	}

	areas := make([]BlueprintArea, 0, int(areaCount))
	for index := 0; index < int(areaCount); index++ {
		area, err := readBlueprintArea(reader)
		if err != nil {
			return BlueprintBinary{}, err
		}
		areas = append(areas, area)
	}

	buildingCount, err := reader.readInt32()
	if err != nil {
		return BlueprintBinary{}, err
	}
	if buildingCount < 0 {
		return BlueprintBinary{}, fmt.Errorf("蓝图建筑数量无效: %d", buildingCount)
	}
	if int(buildingCount) > maxBlueprintBuildingCount {
		return BlueprintBinary{}, fmt.Errorf("蓝图建筑数量超出上限: %d（最大允许 %d）", buildingCount, maxBlueprintBuildingCount)
	}
	maxPossibleBuildings := reader.remaining() / minBlueprintBuildingBytes
	if int(buildingCount) > maxPossibleBuildings {
		return BlueprintBinary{}, fmt.Errorf("蓝图建筑数量与二进制数据长度不匹配: 声明 %d 个，剩余字节最多容纳 %d 个", buildingCount, maxPossibleBuildings)
	}

	initialCap := int(buildingCount)
	if initialCap > initialBlueprintBuildingCap {
		initialCap = initialBlueprintBuildingCap
	}
	buildings := make([]BlueprintBuilding, 0, initialCap)
	for index := 0; index < int(buildingCount); index++ {
		building, err := readBlueprintBuilding(reader)
		if err != nil {
			return BlueprintBinary{}, fmt.Errorf("解析第 %d 个建筑失败: %w", index+1, err)
		}
		buildings = append(buildings, building)
	}

	return BlueprintBinary{
		Version:          version,
		CursorOffset:     BlueprintPointInt{X: cursorOffsetX, Y: cursorOffsetY},
		CursorTargetArea: cursorTargetArea,
		DragBoxSize:      BlueprintPointInt{X: dragBoxSizeX, Y: dragBoxSizeY},
		PrimaryAreaIdx:   primaryAreaIdx,
		Areas:            areas,
		Buildings:        buildings,
	}, nil
}

// readBlueprintArea 读取单个区域记录。
// 职责：按文档顺序读取区域字段。
// 使用：readBlueprintBinary 循环调用。
// 边界：读取失败立即返回，避免后续字段错位。
func readBlueprintArea(reader *blueprintBinaryReader) (BlueprintArea, error) {
	index, err := reader.readInt8()
	if err != nil {
		return BlueprintArea{}, err
	}
	parentIndex, err := reader.readInt8()
	if err != nil {
		return BlueprintArea{}, err
	}
	tropicAnchor, err := reader.readInt16()
	if err != nil {
		return BlueprintArea{}, err
	}
	areaSegments, err := reader.readInt16()
	if err != nil {
		return BlueprintArea{}, err
	}
	anchorLocalOffsetX, err := reader.readInt16()
	if err != nil {
		return BlueprintArea{}, err
	}
	anchorLocalOffsetY, err := reader.readInt16()
	if err != nil {
		return BlueprintArea{}, err
	}
	width, err := reader.readInt16()
	if err != nil {
		return BlueprintArea{}, err
	}
	height, err := reader.readInt16()
	if err != nil {
		return BlueprintArea{}, err
	}

	return BlueprintArea{
		Index:              index,
		ParentIndex:        parentIndex,
		TropicAnchor:       tropicAnchor,
		AreaSegments:       areaSegments,
		AnchorLocalOffsetX: anchorLocalOffsetX,
		AnchorLocalOffsetY: anchorLocalOffsetY,
		Width:              width,
		Height:             height,
	}, nil
}

// readBlueprintPointFloat 读取三维 float32 坐标。
// 职责：统一读取 x/y/z 三个连续小端浮点数。
// 使用：建筑首端和第二端坐标读取时调用。
// 边界：不做坐标合法性判断。
func readBlueprintPointFloat(reader *blueprintBinaryReader) (BlueprintPointFloat, error) {
	x, err := reader.readFloat32()
	if err != nil {
		return BlueprintPointFloat{}, err
	}
	y, err := reader.readFloat32()
	if err != nil {
		return BlueprintPointFloat{}, err
	}
	z, err := reader.readFloat32()
	if err != nil {
		return BlueprintPointFloat{}, err
	}
	return BlueprintPointFloat{X: x, Y: y, Z: z}, nil
}

// blueprintBinaryReader 提供带越界检查的小端读取器。
// 职责：封装蓝图二进制读取偏移和基础类型读取方法。
// 使用：解析器内部按字段顺序读取。
// 边界：不是通用流式 reader，只处理内存中的完整 payload。
type blueprintBinaryReader struct {
	// data 职责：保存完整二进制 payload；使用：readBytes 切片读取；边界：解析期间只读。
	data []byte
	// offset 职责：保存当前读取偏移；使用：每次成功读取后推进；边界：越界时不推进。
	offset int
}

// newBlueprintBinaryReader 创建蓝图二进制读取器。
// 职责：初始化 payload 和偏移。
// 使用：ParseBlueprintCode 解压完成后调用。
// 边界：不复制 data，调用方不应在解析期间修改切片。
func newBlueprintBinaryReader(data []byte) *blueprintBinaryReader {
	return &blueprintBinaryReader{data: data}
}

// remaining 返回尚未读取的字节数。
// 职责：辅助尾部校验和错误提示。
// 使用：ParseBlueprintCode 和 readBytes 调用。
// 边界：offset 异常时返回 0 兜底。
func (reader *blueprintBinaryReader) remaining() int {
	if reader.offset >= len(reader.data) {
		return 0
	}
	return len(reader.data) - reader.offset
}

// readBytes 读取固定长度字节片段。
// 职责：执行统一越界检查并推进偏移。
// 使用：基础类型读取和建筑 content 读取调用。
// 边界：长度为负或超过剩余字节时返回错误。
func (reader *blueprintBinaryReader) readBytes(length int) ([]byte, error) {
	if length < 0 {
		return nil, fmt.Errorf("读取长度无效: %d", length)
	}
	if length > reader.remaining() {
		return nil, fmt.Errorf("蓝图二进制读取越界: offset=%d need=%d remaining=%d", reader.offset, length, reader.remaining())
	}
	start := reader.offset
	reader.offset += length
	return reader.data[start:reader.offset], nil
}

// readInt8 读取有符号 8 位整数。
// 职责：按蓝图字段类型读取 int8。
// 使用：区域、建筑槽位和偏移字段读取。
// 边界：越界时返回错误。
func (reader *blueprintBinaryReader) readInt8() (int8, error) {
	data, err := reader.readBytes(1)
	if err != nil {
		return 0, err
	}
	return int8(data[0]), nil
}

// readUInt8 读取无符号 8 位整数。
// 职责：按蓝图字段类型读取 uint8。
// 使用：区域数量读取。
// 边界：越界时返回错误。
func (reader *blueprintBinaryReader) readUInt8() (uint8, error) {
	data, err := reader.readBytes(1)
	if err != nil {
		return 0, err
	}
	return data[0], nil
}

// readInt16 读取小端有符号 16 位整数。
// 职责：按蓝图字段类型读取 int16。
// 使用：区域尺寸、物品 ID、配方和过滤器字段读取。
// 边界：越界时返回错误。
func (reader *blueprintBinaryReader) readInt16() (int16, error) {
	data, err := reader.readBytes(2)
	if err != nil {
		return 0, err
	}
	return int16(binary.LittleEndian.Uint16(data)), nil
}

// readInt32 读取小端有符号 32 位整数。
// 职责：按蓝图字段类型读取 int32。
// 使用：头部、建筑索引、连接索引和参数字段读取。
// 边界：越界时返回错误。
func (reader *blueprintBinaryReader) readInt32() (int32, error) {
	data, err := reader.readBytes(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.LittleEndian.Uint32(data)), nil
}

// readFloat32 读取小端 float32。
// 职责：按蓝图字段类型读取坐标和角度。
// 使用：建筑坐标、yaw、tilt 和 pitch 字段读取。
// 边界：越界时返回错误，不检查 NaN 或无穷值。
func (reader *blueprintBinaryReader) readFloat32() (float32, error) {
	data, err := reader.readBytes(4)
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(binary.LittleEndian.Uint32(data)), nil
}

// read7BitEncodedInt 读取 C# BinaryWriter 写入的 7-bit LEB128 变长无符号整数。
// 职责：解析 -102 建筑记录中 content 字段的 UTF-8 字节长度前缀。
// 使用：readBlueprintBuildingCommon 在 declaredLength > 0 时调用。
// 边界：超过 5 字节或数值溢出 int32 正范围时返回错误，防止损坏数据触发大内存分配。
func (reader *blueprintBinaryReader) read7BitEncodedInt() (int, error) {
	var value uint32
	for shift := uint(0); shift < 35; shift += 7 {
		b, err := reader.readUInt8()
		if err != nil {
			return 0, err
		}
		if shift == 28 && b > 7 {
			return 0, fmt.Errorf("建筑内容变长长度前缀溢出")
		}
		value |= uint32(b&0x7F) << shift
		if b&0x80 == 0 {
			return int(value), nil
		}
	}
	return 0, fmt.Errorf("建筑内容变长长度前缀未正常结束")
}
