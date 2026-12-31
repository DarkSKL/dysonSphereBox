package blueprint

// 文件职责：把逐建筑选择记录格式的蓝图适配给按整图版本读取的预览库。
// 使用：仅处理工厂服务为预览独立解码的文档。边界：不更改导出协议，不猜测或丢弃无法表达的姿态。

import "math"

// AdaptPreviewLayout 职责：选择全图均可无损读取的记录布局。使用：在严格解码的预览副本上调用，返回是否需要重新编码。
// 边界：原地修改仅限本次副本，布局不兼容时不改文档。地基、补丁和建筑文本不能降级到旧版。
// 逻辑流：逐条核对两种布局能否表示原字段，再优先沿用原串，其次统一为紧凑布局，必要时回退旧布局。
func (d *Document) AdaptPreviewLayout() (bool, error) {
	compactHeader := d.BinaryVersion >= 2
	canCompact, canOld := true, d.Patch == 0 && d.Reform == nil
	mismatch := false
	for i := range d.Buildings {
		b := &d.Buildings[i]
		compact := b.Num <= -101
		mismatch = mismatch || compactHeader != compact
		// 库只为这两组原版物品读取额外姿态，并用下一条记录的非负索引判断紧凑记录边界。
		belt := b.ItemID >= 2001 && b.ItemID <= 2003
		sorter := b.ItemID >= 2011 && b.ItemID <= 2014
		if i > 0 && b.Index < 0 || b.ItemID >= 2004 && b.ItemID <= 2009 || b.ItemID >= 2015 && b.ItemID <= 2019 {
			canCompact = false
		}
		if compact {
			// 旧记录只有一个倾角，传送带的 Tilt2 由 Tilt 派生，只有分拣器单独存储两端姿态。
			if b.Content != "" || b.ItemID > 2010 && b.ItemID < 2020 &&
				(math.Float32bits(b.Pitch) != 0 || math.Float32bits(b.Tilt2) != 0 || math.Float32bits(b.Pitch2) != 0) {
				canOld = false
			}
		} else if !sorter && (!samePreviewEndpoints(b) || !belt && math.Float32bits(b.Tilt) != 0) {
			canCompact = false
		}
	}
	if !mismatch && (!compactHeader || canCompact) {
		return false, nil
	}
	if !canCompact && !canOld {
		return false, fail("BP_E_PREVIEW_LAYOUT", "当前预览器无法同时保留这张蓝图的建筑姿态、文字和地基信息，已停止预览。原图未改动。")
	}
	if canCompact {
		d.BinaryVersion = 2
	} else {
		d.BinaryVersion = min(d.BinaryVersion, 1)
	}
	for i := range d.Buildings {
		b := &d.Buildings[i]
		if canCompact && b.Num > -101 {
			b.Num, b.RecordLayout = -101, "v1"
		} else if !canCompact && b.Num <= -101 {
			b.Num, b.RecordLayout = -100, "v1-old"
		}
	}
	d.OriginalGzip = nil
	return true, nil
}

// samePreviewEndpoints 职责：检查旧记录的次端能否由首端复原。使用：紧凑布局仅分拣器单独写次端。边界：按浮点位核对，保留负零。
func samePreviewEndpoints(b *Building) bool {
	return math.Float32bits(b.Yaw) == math.Float32bits(b.Yaw2) &&
		math.Float32bits(b.LocalOffset.X) == math.Float32bits(b.LocalOffset2.X) &&
		math.Float32bits(b.LocalOffset.Y) == math.Float32bits(b.LocalOffset2.Y) &&
		math.Float32bits(b.LocalOffset.Z) == math.Float32bits(b.LocalOffset2.Z)
}
