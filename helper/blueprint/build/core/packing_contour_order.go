package build

// 文件职责：按既有检测顺序排列密铺轮廓，避免在比较排序中反复交换大碰撞体。
// 使用：所有附属轮廓追加完成后；边界：每类内部保留输入次序，不移动任何实体或改变碰撞判据。

// denseContourClass 职责：将轮廓种类映射为固定优先级；使用：分组计数并保持同类次序；边界：未列出的种类保持原有末组位置。
func denseContourClass(kind string) int {
	switch kind {
	case "static":
		return 0
	case "inserter":
		return 1
	case "port":
		return 2
	case "dense-node":
		return 3
	default:
		return 4
	}
}

// orderDenseContour 职责：对五类轮廓做稳定计数排序；使用：先登记每个原始元素的目标位置，再沿置换环原地交换；边界：已有序时不分配索引，不持有轮廓副本。
func orderDenseContour(shapes []packingShape) {
	var starts [5]int
	sorted, last := true, 0
	for i := range shapes {
		class := denseContourClass(shapes[i].kind)
		if class < last {
			sorted = false
		}
		starts[class]++
		last = class
	}
	if sorted {
		return
	}
	sum := 0
	for i, n := range starts {
		starts[i] = sum
		sum += n
	}
	dest := make([]int, len(shapes))
	for i := range shapes {
		class := denseContourClass(shapes[i].kind)
		dest[i] = starts[class]
		starts[class]++
	}
	for i := range dest {
		for dest[i] != i {
			j := dest[i]
			shapes[i], shapes[j] = shapes[j], shapes[i]
			dest[i], dest[j] = dest[j], j
		}
	}
}
