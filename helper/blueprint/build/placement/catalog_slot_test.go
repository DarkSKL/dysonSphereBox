package placement

// 文件职责：核对分拣器单槽读取的结果与隔离性；使用：动态建造盒及原生槽位适配；边界：不引入游戏目录外的默认槽位。

import "testing"

// TestInserterSlotIsolation 职责：验证按值返回与物品模型校验；使用：单槽读及整份几何副本修改；边界：未知模型和已知模型的缺失槽位各有独立错误语义。
func TestInserterSlotIsolation(t *testing.T) {
	original := Pose{Position: [3]float32{1, 2, 3}, Rotation: [4]float32{1, 0, 0, 0}, LocalScale: [3]float32{1, 1, 1}}
	catalog := Catalog{models: map[int]catalogModel{4: {Items: []int{3}, Geometry: &PrefabGeometry{SlotPoses: []Pose{original}}}}}
	whole, err := catalog.Geometry(3, 4)
	if err != nil {
		t.Fatal(err)
	}
	whole.SlotPoses[0].Position[2] = 0
	slot, ok, err := catalog.InserterSlot(3, 4, 0)
	if err != nil || !ok || slot != original {
		t.Fatal("完整副本污染目录或读取错误")
	}
	slot.LocalScale[0] = 0
	if got, ok, err := catalog.InserterSlot(3, 4, 0); err != nil || !ok || got != original {
		t.Fatal("单槽修改泄漏")
	}
	for _, ix := range []int{-1, 1} {
		if _, ok, err := catalog.InserterSlot(3, 4, ix); err != nil || ok {
			t.Fatal("越界槽位被接受")
		}
	}
	if _, ok, err := catalog.InserterSlot(2, 4, 0); err == nil || ok {
		t.Fatal("错误物品被接受")
	}
}
