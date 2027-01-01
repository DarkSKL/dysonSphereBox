package blueprint

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"testing"
)

// TestBuildingBinaryFields 以独立的小端写法核对四代记录共用的混合字段，覆盖塔参数和截断位置。
func TestBuildingBinaryFields(t *testing.T) {
	point := Point{X: -1.25, Y: math.Float32frombits(0x80000000), Z: 7.5}
	parameters := []int32{math.MinInt32, -3, 0, 0x12345678, math.MaxInt32}
	var legacy bytes.Buffer
	fields := []any{int8(-1), int16(-101), point, parameters, uint32(0x87654321)}
	for _, value := range fields {
		if err := binary.Write(&legacy, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	w := writer{}
	w.write(fields...)
	if !bytes.Equal(w.data, legacy.Bytes()) {
		t.Fatalf("字段编码不同：%x，预期 %x", w.data, legacy.Bytes())
	}
	got := make([]int32, len(parameters))
	var slot int8
	var marker int16
	var position Point
	var tail uint32
	r := reader{data: legacy.Bytes()}
	r.read(&slot, &marker, &position, got, &tail)
	if r.err != nil || r.pos != legacy.Len() || slot != -1 || marker != -101 ||
		position != point || math.Float32bits(position.Y) != math.Float32bits(point.Y) ||
		!reflect.DeepEqual(got, parameters) || tail != 0x87654321 {
		t.Fatalf("混合字段读回不符：%v %d %d %+v %v %x", r.err, slot, marker, position, got, tail)
	}
	r = reader{data: legacy.Bytes()[:legacy.Len()-1]}
	r.read(&slot, &marker, &position, got, &tail)
	var invalid *Error
	if !errors.As(r.err, &invalid) || invalid.Code != "BP_E_TRUNCATED" || r.pos != legacy.Len()-4 {
		t.Fatalf("截断字段位置 %d，错误 %v", r.pos, r.err)
	}
}
