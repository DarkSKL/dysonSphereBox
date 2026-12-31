package planet

// 文件职责：在制造落位缓存的一页中连续存放同一字段，批量压缩坐标和连接。
// 使用：写入与回放共用字段顺序，分批复制参数。边界：只用于任务内复用，不改变游戏蓝图。

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"io"
	"math"
	"slices"
)

// placementColumns 在本批内按列访问每一条实体，使用浮点原始位，不舍入坐标和角度。
type placementColumns struct {
	data           []byte
	n, row, offset int
	read           bool
}

// next 定位当前列的本行字节，并移到下一列。
func (p *placementColumns) next(width int) []byte {
	start := p.offset + p.row*width
	p.offset += p.n * width
	return p.data[start : start+width]
}

// placementInteger 按同一列宽记录带符号的索引、型号和带口。
func placementInteger[T int8 | int16 | int32](p *placementColumns, x *T) {
	b := p.next(4)
	if p.read {
		*x = T(binary.LittleEndian.Uint32(b))
	} else {
		binary.LittleEndian.PutUint32(b, uint32(*x))
	}
}

// localValue 逐位保存局部坐标与姿态。
func (p *placementColumns) localValue(x *float32) {
	b := p.next(4)
	if p.read {
		*x = math.Float32frombits(binary.LittleEndian.Uint32(b))
	} else {
		binary.LittleEndian.PutUint32(b, math.Float32bits(*x))
	}
}

// coordinate 逐位保存球面绝对坐标。
func (p *placementColumns) coordinate(x *float64) {
	b := p.next(8)
	if p.read {
		*x = math.Float64frombits(binary.LittleEndian.Uint64(b))
	} else {
		binary.LittleEndian.PutUint64(b, math.Float64bits(*x))
	}
}

// placementSizes 按顺序记录变长字段长度。参数长度以 int32 项计，其余按字节计。
type placementSizes struct{ layout, module, content, parameters, tail int32 }

// placementSliceSize 用负一标识不存在的参数或尾部，区分显式空切片。
func placementSliceSize[T any](v []T) int32 {
	if v == nil {
		return -1
	}
	return int32(len(v))
}

const placementPageSize = 512

// 六个绝对坐标与物品号各占八字节，二十七个建筑标量和五个长度各占四字节。
const placementRowBytes = 7*8 + 32*4

// fields 在同一处登记两端位置、姿态、标识、端口和变长字段大小。仅回放时改写对象。
func (p *placementColumns) fields(i int, o *Object) placementSizes {
	p.row, p.offset = i, 0
	b := &o.Building
	p.coordinate(&o.First.Longitude)
	p.coordinate(&o.First.Latitude)
	p.coordinate(&o.First.Height)
	p.coordinate(&o.Second.Longitude)
	p.coordinate(&o.Second.Latitude)
	p.coordinate(&o.Second.Height)
	item := p.next(8)
	if p.read {
		o.Item = int(binary.LittleEndian.Uint64(item))
	} else {
		binary.LittleEndian.PutUint64(item, uint64(o.Item))
	}
	placementInteger(p, &b.Num)
	placementInteger(p, &b.Index)
	placementInteger(p, &b.ItemID)
	placementInteger(p, &b.ModelIndex)
	placementInteger(p, &b.AreaIndex)
	p.localValue(&b.LocalOffset.X)
	p.localValue(&b.LocalOffset.Y)
	p.localValue(&b.LocalOffset.Z)
	p.localValue(&b.Yaw)
	p.localValue(&b.Tilt)
	p.localValue(&b.Pitch)
	p.localValue(&b.LocalOffset2.X)
	p.localValue(&b.LocalOffset2.Y)
	p.localValue(&b.LocalOffset2.Z)
	p.localValue(&b.Yaw2)
	p.localValue(&b.Tilt2)
	p.localValue(&b.Pitch2)
	placementInteger(p, &b.OutputObjIdx)
	placementInteger(p, &b.InputObjIdx)
	placementInteger(p, &b.OutputToSlot)
	placementInteger(p, &b.InputFromSlot)
	placementInteger(p, &b.OutputFromSlot)
	placementInteger(p, &b.InputToSlot)
	placementInteger(p, &b.OutputOffset)
	placementInteger(p, &b.InputOffset)
	placementInteger(p, &b.RecipeID)
	placementInteger(p, &b.FilterID)
	s := placementSizes{int32(len(b.RecordLayout)), int32(len(o.Module)), int32(len(b.Content)), placementSliceSize(b.Parameters), placementSliceSize(b.RawTail)}
	placementInteger(p, &s.layout)
	placementInteger(p, &s.module)
	placementInteger(p, &s.content)
	placementInteger(p, &s.parameters)
	placementInteger(p, &s.tail)
	return s
}

// encodePlacementPages 只暂存一页的固定列和变长参数，随时响应其他工地退件引发的取消。
func encodePlacementPages(ctx context.Context, objects []Object) []byte {
	var output bytes.Buffer
	w, err := flate.NewWriter(&output, flate.BestSpeed)
	if err != nil {
		return nil
	}
	data := make([]byte, min(len(objects), placementPageSize)*placementRowBytes)
	for page := range slices.Chunk(objects, placementPageSize) {
		if ctx.Err() != nil {
			return nil
		}
		data = data[:len(page)*placementRowBytes]
		c := placementColumns{data: data, n: len(page)}
		for i := range page {
			c.fields(i, &page[i])
		}
		for i := range page {
			o := &page[i]
			data = append(data, o.Building.RecordLayout...)
			data = append(data, o.Module...)
			data = append(data, o.Building.Content...)
			for _, v := range o.Building.Parameters {
				data = binary.LittleEndian.AppendUint32(data, uint32(v))
			}
			data = append(data, o.Building.RawTail...)
		}
		if _, err := w.Write(data); err != nil {
			return nil
		}
	}
	if ctx.Err() != nil || w.Close() != nil {
		return nil
	}
	return bytes.Clone(output.Bytes())
}

// decodePlacementPages 职责：把回放实体直接解码到本次施工的零值区间。
// 使用：接续已有对象或独立解码制造前缀。边界：参数各自拥有，任何一页失败都要丢弃整个新缓冲区。
func decodePlacementPages(data []byte, objects []Object) bool {
	r := flate.NewReader(bytes.NewReader(data))
	defer r.Close()
	body := make([]byte, min(len(objects), placementPageSize)*placementRowBytes)
	var buf []byte
	left := int64(manufacturingPlacementLimit)
	for page := range slices.Chunk(objects, placementPageSize) {
		c := placementColumns{data: body[:len(page)*placementRowBytes], n: len(page), read: true}
		if _, err := io.ReadFull(r, c.data); err != nil {
			return false
		}
		for i := range page {
			o := &page[i]
			b := &o.Building
			s := c.fields(i, o)
			if s.layout < 0 || s.module < 0 || s.content < 0 || s.parameters < -1 || s.tail < -1 {
				return false
			}
			size := int64(s.layout) + int64(s.module) + int64(s.content) + int64(max(s.parameters, 0))*4 + int64(max(s.tail, 0))
			if size > left {
				return false
			}
			left -= size
			buf = slices.Grow(buf[:0], int(size))[:size]
			if _, err := io.ReadFull(r, buf); err != nil {
				return false
			}
			content := s.layout + s.module
			params := content + s.content
			b.RecordLayout = string(buf[:s.layout])
			o.Module = string(buf[s.layout:content])
			b.Content = string(buf[content:params])
			rest := buf[params:]
			if s.parameters >= 0 {
				b.Parameters = make([]int32, s.parameters)
				for j := range b.Parameters {
					b.Parameters[j] = int32(binary.LittleEndian.Uint32(rest))
					rest = rest[4:]
				}
			}
			if s.tail >= 0 {
				b.RawTail = append([]byte{}, rest...)
			}
		}
	}
	var extra [1]byte
	if n, err := r.Read(extra[:]); n != 0 || err != io.EOF {
		return false
	}
	return true
}
