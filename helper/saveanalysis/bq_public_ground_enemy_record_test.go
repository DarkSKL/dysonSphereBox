package saveanalysis

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"io"
	"math"
	"testing"

	"DysonSphereBox/helper/saveanalysis/galaxy"
)

func TestGroundEnemyStaticRecordOnly(t *testing.T) {
	const proto, model = 8124, 296
	for _, c := range []struct {
		name                      string
		dynamic, space, localized byte
		want                      bool
	}{
		{"地面静态已本地化", 0, 0, 1, true},
		{"地面静态未本地化", 0, 0, 0, true},
		{"地面移动", 1, 0, 1, false},
		{"太空静态", 0, 1, 1, false},
		{"太空移动", 1, 1, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := []byte{0}
			data = binary.LittleEndian.AppendUint32(data, 557)
			data = binary.LittleEndian.AppendUint16(data, proto)
			data = binary.LittleEndian.AppendUint16(data, model)
			data = binary.LittleEndian.AppendUint32(data, 6401)
			data = binary.LittleEndian.AppendUint32(data, 0)
			data = binary.LittleEndian.AppendUint16(data, 8)
			data = binary.LittleEndian.AppendUint16(data, 0)
			data = append(data, c.dynamic, c.space, c.localized, 0)
			if c.space != 0 {
				data = append(data, make([]byte, 24)...)
			} else {
				// 1, 2, -3 为 IEEE754 单精度位置。
				for _, bits := range []uint32{0x3f800000, 0x40000000, 0xc0400000} {
					data = binary.LittleEndian.AppendUint32(data, bits)
				}
			}
			data = append(data, make([]byte, 12)...)
			data = binary.LittleEndian.AppendUint32(data, 0x3f800000)
			if c.dynamic != 0 {
				data = append(data, make([]byte, 12)...)
			}
			data = append(data, make([]byte, 14)...)
			switch {
			case c.space == 0 && c.dynamic == 0:
				data = append(data, make([]byte, 10)...)
			case c.space != 0 && c.dynamic == 0:
				data = append(data, make([]byte, 12)...)
			case c.space != 0 && c.dynamic != 0:
				data = append(data, make([]byte, 4)...)
			}
			data = append(data, 0)
			r := reader{data: data}
			got := r.readEnemyData()
			if r.offset != int64(len(data)) || (got != nil) != c.want {
				t.Fatalf("实体角色读取不符：记录 %v，读取 %d/%d", got, r.offset, len(data))
			}
			if got != nil {
				building := got.building()
				if building.ID != 557 || building.ProtoID != proto || building.ModelIndex != model || got.planetID != 6401 || got.localized != (c.localized != 0) ||
					building.Position != (galaxy.Vector{X: 1, Y: 2, Z: -3}) || building.Rotation != ([4]float64{0, 0, 0, 1}) {
					t.Fatalf("静态实体姿态不符：%+v", building)
				}
			}
		})
	}
}

func TestGroundEnemySaveBuildGate(t *testing.T) {
	r := reader{saveFormat: 7}
	header := &layoutGameSave{minorGameVersion: 10, releaseGameVersion: 35, buildGameVersion: 29151}
	r.gameVersion(header)
	header.buildGameVersion--
	defer func() {
		if _, ok := recover().(decodeError); !ok {
			t.Fatal("未经核实的旧构建应被选档版本门拒绝")
		}
	}()
	r.gameVersion(header)
}

func TestGroundEnemyConnectorPoolRejectsUnavailableLinks(t *testing.T) {
	const length = float32(12.35737896)
	cases := []struct {
		name            string
		id, enemy, base int
		length          float32
		want            bool
	}{
		{"与槽位对应的轨道", 1, 32, 1, length, true},
		{"错槽位", 2, 32, 1, length, false},
		{"没有反向实体", 1, 0, 1, length, false},
		{"不关联基地", 1, 32, 0, length, false},
		{"无有效长度", 1, 32, 1, 0, false},
		{"无穷长度", 1, 32, 1, float32(math.Inf(1)), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// DataPool 头为容量、cursor 和 recycleCursor，保存一个 slot。
			data := make([]byte, 4)
			data = binary.LittleEndian.AppendUint32(data, 2)
			data = binary.LittleEndian.AppendUint32(data, 0)
			data = append(data, 0)
			data = binary.LittleEndian.AppendUint16(data, uint16(c.id))
			data = binary.LittleEndian.AppendUint32(data, uint32(c.enemy))
			data = binary.LittleEndian.AppendUint32(data, 9)
			data = binary.LittleEndian.AppendUint32(data, uint32(c.base))
			data = binary.LittleEndian.AppendUint32(data, math.Float32bits(c.length))
			data = binary.LittleEndian.AppendUint32(data, 10)
			data = binary.LittleEndian.AppendUint16(data, 26)
			data = binary.LittleEndian.AppendUint16(data, 0)
			r := reader{data: data}
			pool := r.readDataPool_DFGConnectorComponent_()
			v, ok := pool.entries[1]
			if r.offset != int64(len(data)) || ok != c.want || (ok && (v.enemyID != 32 || v.baseID != 1 || v.length != length)) {
				t.Fatalf("轨道池读数或身份校验错误：%+v，%d/%d", pool.entries, r.offset, len(data))
			}
		})
	}
}

// publicEnemyFactory is a zero-initialized synthetic version-10 factory, not a saved user planet.
// Its only initialized facilities are a parent (slot 1), an unlocalized static rail (slot 2),
// and a connector (slot 1). Package tests patch individual serialized fields before normal decoding.
const publicEnemyFactory = "H4sIAAAAAAACCu3S3wnCMBDH8d+lvugSheKbQ4iKu3QMx3GD+ibO4A7OoQXBNGDzxzzJ9wMt6bW5XnJZSeoFAAAAAAAAAAAAAACAv2YZ7/1x4wcv7dr6yUfj/bGXzjepO0xTnrbff+Fe17XdBNmUkS2+pKx1mldYaJEwL3Wc+1yS34/VqtsS99R5MWdlPVLptIrcp5RxuHwXdR+OO1Vs/9wR/LUtsc2N5bSZ2sN4k1HnE/8S6TOwJgAA"

func TestGroundEnemyFactoryRequiresMatchingParentAndConnector(t *testing.T) {
	const (
		parentLocalized = 8828 // EnemyData field in parent slot.
		childID         = 8884
		childOwner      = 8900
		childPos        = 8908
		childConnector  = 8952
		baseParentID    = 9372
		linkEnemyID     = 9568
		linkBaseID      = 9576
	)
	const railLength = float32(12.357378960)
	cases := []struct {
		name   string
		mutate func([]byte)
		keep   bool
		length float32
	}{
		{"原版104类静态未本地化设施", func([]byte) {}, true, railLength},
		{"主基地实体暂缺", func(b []byte) { b[baseParentID] = 0 }, false, 0},
		{"关联另一个基地", func(b []byte) { b[childOwner] = 2 }, false, 0},
		{"主基地尚未本地化", func(b []byte) { b[parentLocalized] = 0 }, false, 0},
		{"未本地化子设施没有真实位置", func(b []byte) { clear(b[childPos : childPos+12]) }, false, 0},
		{"子设施ID不对应敌实体槽位", func(b []byte) { b[childID] = 7 }, false, 0},
		{"无连接器ID保留原盒", func(b []byte) { b[childConnector] = 0 }, true, 0},
		{"轨道连接器指向另一实体", func(b []byte) { b[linkEnemyID] = 3 }, true, 0},
		{"轨道连接器指向另一基地", func(b []byte) { b[linkBaseID] = 2 }, true, 0},
	}
	compressed, err := base64.StdEncoding.DecodeString(publicEnemyFactory)
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	packed, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := bytes.Clone(packed)
			c.mutate(data)
			r := reader{data: data, surfaces: map[int64]*planetSurface{}}
			result := r.readPlanetFactory()
			var rail *GroundEnemy
			for i := range r.surfaces[104].groundEnemies {
				entry := &r.surfaces[104].groundEnemies[i]
				if entry.ProtoID == 8127 {
					rail = entry
				}
			}
			if result.planetId != 104 || r.offset != int64(len(data)) || (rail != nil) != c.keep ||
				(rail != nil && (rail.ModelIndex != 299 || rail.ID != 2 || rail.ConnectorLength != c.length)) {
				t.Fatalf("静态地面轨道原厂区保留、链路或读取边界不一致：rail=%+v, offset=%d/%d", rail, r.offset, len(data))
			}
		})
	}
}
