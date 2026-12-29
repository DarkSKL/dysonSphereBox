package density

// 文件职责：核验紧凑编号索引保留采样器的严格输入要求；边界：覆盖稀疏编号、异常索引和裁切边。

import (
	"errors"
	"testing"

	"DysonSphereBox/helper/blueprint"
)

// TestCargoSamplerRecordIDs 使用乱序编号重建主链，并确保原型和编号错误不会被稀疏回退掩盖。
func TestCargoSamplerRecordIDs(t *testing.T) {
	up := CargoPoint{0, 1, 0}
	records := []blueprint.Building{
		{Index: 21, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: 7},
		{Index: 7, ItemID: 2001, ModelIndex: 35, InputObjIdx: -1, OutputObjIdx: 91},
	}
	positions := []CargoPoint{{0, 0, 0}, {1, 0, 0}}
	makeSampler := func() (*CargoSampler, error) { return NewCargoSampler(records, positions, CargoOptions{PlanarUp: &up}) }
	s, err := makeSampler()
	if err != nil {
		t.Fatal(err)
	}
	if s.belt(21).node.next != 7 || !s.belt(7).node.unknownNext || s.belt(7).path.previous != 21 {
		t.Fatal("乱序或裁切邻接被改变")
	}
	for _, id := range []int32{-1, 21} {
		records[1].Index = id
		if _, err := makeSampler(); !errors.Is(err, ErrCargoGeometry) {
			t.Fatalf("非法编号 %d 未被拒绝 %v", id, err)
		}
	}
	records[1].Index = 7
	records[1].OutputObjIdx = 7
	if _, err := makeSampler(); !errors.Is(err, ErrCargoGeometry) {
		t.Fatalf("自连接未被拒绝 %v", err)
	}
}

// TestCargoSamplerConcurrentSparseChain 职责：验证稀疏协议编号、非带穿插和并发采样；使用：混合记录按原编号取货；边界：构造完成后外部坐标和连接的改写不能污染缓存。
func TestCargoSamplerConcurrentSparseChain(t *testing.T) {
	ids := []int32{42, 20, 2000000000, 31, 53, 60, 16}
	var r []blueprint.Building
	var positions []CargoPoint
	for i, id := range ids {
		belt := blueprint.Building{ItemID: 2001, ModelIndex: 35, Index: id, InputObjIdx: -1, OutputObjIdx: -1}
		if i+1 < len(ids) {
			belt.OutputObjIdx = ids[i+1]
		}
		r = append(r, blueprint.Building{ItemID: 2302, Index: int32(100 + i)}, belt)
		positions = append(positions, CargoPoint{float64(i), 2, 1}, CargoPoint{float64(i) * 1.256, 0, 0})
	}
	up := CargoPoint{0, 1, 0}
	s, err := NewCargoSampler(r, positions, CargoOptions{PlanarUp: &up})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.belts) != len(ids) || s.belt(100) != nil || s.belt(-1) != nil {
		t.Fatal("非带或缺失编号误入运货图")
	}
	if _, err := s.ResolveAt(100, 0); !errors.Is(err, ErrCargoBoundary) {
		t.Fatalf("非带边界错误 %v", err)
	}
	original, err := s.ResolveAt(31, 0)
	if err != nil {
		t.Fatal(err)
	}
	clear(positions)
	clear(r)
	for i := 0; i < 12; i++ {
		t.Run("同时查询", func(t *testing.T) {
			t.Parallel()
			for n := 0; n < 80; n++ {
				point, err := s.ResolveAt(31, 0)
				if err != nil || point != original {
					t.Fatalf("重复采样不一致 %v", err)
				}
				id, err := s.PathIdentity(31)
				if err != nil || id.MainInputIndex != ids[2] || id.MainOutputIndex != ids[4] {
					t.Fatalf("主路径错误 %+v %v", id, err)
				}
				if _, err := s.ResolveAt(ids[2], 0); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
