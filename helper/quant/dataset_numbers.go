package quant

// 文件职责：从原型的十进制词法恢复无损计量。使用：配方单机速率、物料和成本计算。边界：旧数据没有词法时按有限浮点回读。

import (
	"fmt"
	"math/big"
	"strings"
)

// ItemSpeedRat 职责：按原始词法精确读取设施工作倍率；使用：精确配方事实与蓝图反算；边界：若合成数据集缺少 ExactItems，自动回退有限浮点解析。
func (d *Dataset) ItemSpeedRat(itemID int) (*big.Rat, error) {
	if d != nil && d.ExactItems != nil {
		if ex, ok := d.ExactItems[itemID]; ok && strings.TrimSpace(ex.Speed) != "" {
			return parseExactRat(ex.Speed)
		}
	}
	return ratFromFloat(d.ByID[itemID].Speed)
}

// ItemSpaceRat 职责：按原始词法精确读取设施占地；使用：LP 成本权重计算；边界：合成数据集缺省时回退有限浮点解析。
func (d *Dataset) ItemSpaceRat(itemID int) (*big.Rat, error) {
	if d != nil && d.ExactItems != nil {
		if ex, ok := d.ExactItems[itemID]; ok && strings.TrimSpace(ex.Space) != "" {
			return parseExactRat(ex.Space)
		}
	}
	return ratFromFloat(d.ByID[itemID].Space)
}

// ItemWorkEnergyRat 职责：按原始词法精确读取设施每 tick 工作能耗；使用：精确功率计算；边界：合成数据集缺省时回退有限浮点解析。
func (d *Dataset) ItemWorkEnergyRat(itemID int) (*big.Rat, error) {
	if d != nil && d.ExactItems != nil {
		if ex, ok := d.ExactItems[itemID]; ok && strings.TrimSpace(ex.WorkEnergyPerTick) != "" {
			return parseExactRat(ex.WorkEnergyPerTick)
		}
	}
	return ratFromFloat(d.ByID[itemID].WorkEnergyPerTick)
}

// RecipeTimeSpendRat 职责：按原始词法精确读取配方耗时 tick；使用：单机执行速率与蓝图反算；边界：合成数据集缺省时回退有限浮点解析。
func (d *Dataset) RecipeTimeSpendRat(r Recipe) (*big.Rat, error) {
	if d != nil && d.ExactRecipes != nil {
		if ex, ok := d.ExactRecipes[r.ID]; ok && strings.TrimSpace(ex.TimeSpend) != "" {
			return parseExactRat(ex.TimeSpend)
		}
	}
	return ratFromFloat(r.TimeSpend)
}

// RecipeItemCountRat 职责：按原始词法精确读取配方第 index 项原料单次计量；使用：精确配方事实与蓝图反算；边界：索引越界报错，合成数据集缺省时回退有限浮点解析。
func (d *Dataset) RecipeItemCountRat(r Recipe, index int) (*big.Rat, error) {
	if index < 0 || index >= len(r.ItemCounts) {
		return nil, qerror("Q_E_DATASET", fmt.Sprintf("配方 %d 原料下标 %d 越界", r.ID, index))
	}
	if d != nil && d.ExactRecipes != nil {
		if ex, ok := d.ExactRecipes[r.ID]; ok && index < len(ex.ItemCounts) && strings.TrimSpace(ex.ItemCounts[index]) != "" {
			return parseExactRat(ex.ItemCounts[index])
		}
	}
	return ratFromFloat(r.ItemCounts[index])
}

// RecipeResultCountRat 职责：按原始词法精确读取配方第 index 项产物单次计量；使用：精确配方事实与蓝图反算；边界：索引越界报错，合成数据集缺省时回退有限浮点解析。
func (d *Dataset) RecipeResultCountRat(r Recipe, index int) (*big.Rat, error) {
	if index < 0 || index >= len(r.ResultCounts) {
		return nil, qerror("Q_E_DATASET", fmt.Sprintf("配方 %d 产物下标 %d 越界", r.ID, index))
	}
	if d != nil && d.ExactRecipes != nil {
		if ex, ok := d.ExactRecipes[r.ID]; ok && index < len(ex.ResultCounts) && strings.TrimSpace(ex.ResultCounts[index]) != "" {
			return parseExactRat(ex.ResultCounts[index])
		}
	}
	return ratFromFloat(r.ResultCounts[index])
}
