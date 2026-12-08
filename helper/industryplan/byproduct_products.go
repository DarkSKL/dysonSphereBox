package industryplan

// 文件职责：将可选副产物加工接入与原订单相同的制造、物流和蓝图核验流程。

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"DysonSphereBox/helper/quant"
)

// Plan 生成玩家的原订单，并在所选配方可用时将净余料加工为额外交付。
func Plan(ctx context.Context, req Request, world World, validate Validator, progress func(Progress)) (Result, error) {
	if len(req.ByproductProductIDs) == 0 {
		return planOrder(ctx, req, world, validate, progress)
	}
	withProducts := req
	withProducts.Quant = req.Quant.WithByproductProducts(req.ByproductProductIDs, !req.AllowByproductSupplement)
	book, err := planOrder(ctx, withProducts, world, validate, progress)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil || (book.Status != "ready" && book.Status != "conditional") || (validate != nil && !book.Verified) {
		// 辅料、运力或施工无法满足选项时，主订单仍按原设置生成。
		primary, primaryErr := planOrder(ctx, req, world, validate, progress)
		if primaryErr == nil && (primary.Status == "ready" || primary.Status == "conditional") {
			primary.Warnings = append(primary.Warnings, "副产物加工未能完成规划，已按原订单交付，剩余物料按仓储设置处理。")
		}
		return primary, primaryErr
	}
	book.ByproductProducts = slices.Clone(book.Plan.ByproductTargets)
	pending := make([]string, 0)
	dataset, err := quant.LoadVanillaDataset(req.Quant.Dataset)
	if err != nil {
		return Result{}, err
	}
	for _, id := range req.ByproductProductIDs {
		if slices.ContainsFunc(book.ByproductProducts, func(p quant.Target) bool { return p.ItemID == id }) {
			continue
		}
		name := dataset.ByID[id].Name
		if name == "" {
			name = strconv.Itoa(id)
		}
		if !slices.Contains(pending, name) {
			pending = append(pending, name)
		}
	}
	if len(pending) > 0 {
		book.Warnings = append(book.Warnings, fmt.Sprintf("副产物加工未产出%s，请核对可用余料、辅料来源和已解锁配方。", strings.Join(pending, "、")))
	}
	return book, nil
}

// retainsByproductOutput 确保充分开发缩减工地后，原已核定的加工产量仍能交付。
func retainsByproductOutput(before, after quant.Result) bool {
	for _, wanted := range before.ByproductTargets {
		if !slices.ContainsFunc(after.ByproductTargets, func(p quant.Target) bool {
			return p.ItemID == wanted.ItemID && wanted.RatePerMinute-p.RatePerMinute <= quant.FlowTolerance(wanted.RatePerMinute, p.RatePerMinute)
		}) {
			return false
		}
	}
	return true
}
