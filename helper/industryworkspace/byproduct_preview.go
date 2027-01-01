package industryworkspace

// 文件职责：组装选购加工品所需的余料量化摘要；使用：产业线工作区 Wails 预览；边界：不保存任务或生成蓝图。

import (
	"context"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// ByproductProductPreview 职责：传递主单余料和加工候选；使用：副产物加工选择栏；边界：不代表多件同时选择后的交付量。
type ByproductProductPreview struct {
	// Leftovers 职责：展示主订单的净余料；使用：解释候选来源；边界：不含预览工序新生成的余料。
	Leftovers []quant.ItemRate `json:"leftovers"`
	// Products 职责：返回当前模式可选的成品；使用：筛选加工品；边界：每项独立试算，不分摊余料。
	Products []quant.Target `json:"products"`
}

// PreviewByproductProducts 职责：按选档科技核算当前主单的净余料；使用：填写交付目标后；边界：不分工、不查地形、不生成蓝图。
func PreviewByproductProducts(ctx context.Context, req Request, world industryplan.World, snapshot *saveanalysis.Snapshot) (ByproductProductPreview, error) {
	if _, _, err := applySnapshotTechnology(&req, snapshot); err != nil {
		return ByproductProductPreview{}, err
	}
	leftovers, products, err := industryplan.PreviewByproductProducts(ctx, req.Planning, world)
	if leftovers == nil {
		leftovers = []quant.ItemRate{}
	}
	if products == nil {
		products = []quant.Target{}
	}
	return ByproductProductPreview{Leftovers: leftovers, Products: products}, err
}
