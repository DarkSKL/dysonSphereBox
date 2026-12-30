package blueprint

// 文件职责：解析物品名称和蓝图标题。使用：量化目标与自动命名。边界：歧义返回候选，文件名按平台规则清理。

import (
	"DysonSphereBox/helper/quant"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// blueprintItemAliases 职责：维护口语化物品别名到数据集标准名称的映射；使用：ResolveItem；边界：键已去除空白并转为小写。
var blueprintItemAliases = map[string]string{
	"蓝糖": "电磁矩阵", "红糖": "能量矩阵", "黄糖": "结构矩阵", "紫糖": "信息矩阵", "绿糖": "引力矩阵", "白糖": "宇宙矩阵",
	"蓝矩阵": "电磁矩阵", "红矩阵": "能量矩阵", "黄矩阵": "结构矩阵", "紫矩阵": "信息矩阵", "绿矩阵": "引力矩阵", "白矩阵": "宇宙矩阵",
	"蓝色矩阵": "电磁矩阵", "红色矩阵": "能量矩阵", "黄色矩阵": "结构矩阵", "紫色矩阵": "信息矩阵", "绿色矩阵": "引力矩阵", "白色矩阵": "宇宙矩阵",
	"铁": "铁矿", "铁矿石": "铁矿", "铜": "铜矿", "铜矿石": "铜矿", "硅": "硅石", "硅矿石": "硅石", "钛": "钛石", "钛矿石": "钛石",
	"石头": "石矿", "煤": "煤矿", "煤矿石": "煤矿", "氢气": "氢", "重氢气": "重氢", "石油": "原油",
	"铁板": "铁块", "铜板": "铜块", "高纯硅": "高纯硅块", "钛板": "钛块", "石砖": "石材",
	"蓝带": "传送带", "黄带": "高速传送带", "绿带": "极速传送带", "蓝爪": "分拣器", "黄爪": "高速分拣器", "绿爪": "极速分拣器",
	"蓝炉": "电弧熔炉", "黄炉": "位面熔炉", "绿炉": "负熵熔炉",
	"蓝台": "制造台 Mk.I", "黄台": "制造台 Mk.II", "绿台": "制造台 Mk.III",
	"紫罐": "粒子容器", "绿马达": "电磁涡轮", "红马达": "电动机",
	"红引擎": "动力引擎", "绿引擎": "推进器", "蓝引擎": "加力推进器",
	"紫块": "钛晶石", "绿晶": "有机晶体", "蓝晶": "金刚石",
}

// ResolveItem 职责：按物品 ID、标准名称、口语别名与唯一子串解析目标物品。
// 使用：solve_production；边界：歧义返回候选名称列表，不擅自猜测。
func ResolveItem(dataset *quant.Dataset, name string, itemID int) (quant.Item, error) {
	if itemID > 0 {
		item, ok := dataset.ByID[itemID]
		if !ok {
			return quant.Item{}, fmt.Errorf("未找到物品 ID %d", itemID)
		}
		return item, nil
	}
	query := normalizeItemName(name)
	if query == "" {
		return quant.Item{}, errors.New("目标物品名称不能为空")
	}
	for _, item := range dataset.Items {
		if normalizeItemName(item.Name) == query {
			return item, nil
		}
	}
	if alias, ok := blueprintItemAliases[query]; ok {
		target := normalizeItemName(alias)
		for _, item := range dataset.Items {
			if normalizeItemName(item.Name) == target {
				return item, nil
			}
		}
	}
	candidates := make([]string, 0, 4)
	seen := map[string]bool{}
	addCandidate := func(candidate string) {
		if candidate == "" || seen[candidate] {
			return
		}
		seen[candidate] = true
		candidates = append(candidates, candidate)
	}
	for _, item := range dataset.Items {
		if item.Type < 0 {
			continue
		}
		normalized := normalizeItemName(item.Name)
		if normalized == "" {
			continue
		}
		if strings.Contains(normalized, query) || (len([]rune(query)) >= 2 && strings.Contains(query, normalized)) {
			addCandidate(item.Name)
		}
	}
	for alias, target := range blueprintItemAliases {
		if strings.Contains(alias, query) {
			addCandidate(target)
		}
	}
	if len(candidates) > 1 {
		sort.Strings(candidates)
	}
	if len(candidates) == 1 {
		for _, item := range dataset.Items {
			if item.Name == candidates[0] {
				return item, nil
			}
		}
	}
	if len(candidates) > 1 {
		shown := candidates
		if len(shown) > 12 {
			shown = shown[:12]
		}
		return quant.Item{}, fmt.Errorf("物品名称“%s”存在歧义，可能是指：%s；请使用完整名称或 itemId", strings.TrimSpace(name), strings.Join(shown, "、"))
	}
	return quant.Item{}, fmt.Errorf("未找到物品“%s”，请使用完整物品名称、itemId 或先调用 describe_dataset 查询", strings.TrimSpace(name))
}

// normalizeItemName 职责：归一化物品名称用于匹配。
// 使用：物品解析；边界：去除全部空白并转小写，不修改其他字符。
func normalizeItemName(value string) string {
	var builder strings.Builder
	for _, char := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsSpace(char) {
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

// itemName 职责：返回物品名称。
// 使用：摘要与自动命名；边界：缺失时回退为物品 ID 文本，不返回空字符串。
func itemName(dataset *quant.Dataset, itemID int) string {
	if dataset != nil {
		if item, ok := dataset.ByID[itemID]; ok && strings.TrimSpace(item.Name) != "" {
			return item.Name
		}
	}
	return fmt.Sprintf("物品 %d", itemID)
}

// AutoName 职责：按工作台默认规则生成蓝图标题。
// 使用：solve_production 提示与 start_blueprint_generation 默认命名；边界：目标名称与产量用 + 连接并追加“每分钟”，去除 Windows 非法字符。
func AutoName(dataset *quant.Dataset, plan quant.Result) string {
	parts := make([]string, 0, len(plan.Targets))
	for _, target := range plan.Targets {
		if target.ItemID == 0 {
			continue
		}
		parts = append(parts, itemName(dataset, target.ItemID)+" "+formatPlanRate(target))
	}
	if len(parts) == 0 {
		return "量化产线"
	}
	return SanitizeName(strings.Join(parts, " + ") + " 每分钟")
}

// formatPlanRate 职责：格式化目标每分钟产量。
// 使用：自动蓝图命名；边界：优先使用精确十进制投影，最多保留两位小数并去除尾随零。
func formatPlanRate(target quant.Target) string {
	value := target.RatePerMinute
	if target.Exact != nil {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(target.Exact.Decimal), 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed > 0 {
			value = parsed
		}
	}
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return "0"
	}
	rounded := math.Round(value*100) / 100
	if rounded == 0 {
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
	text := strconv.FormatFloat(rounded, 'f', 2, 64)
	text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	return text
}

// SanitizeName 职责：清理蓝图名称中的非法文件名字符并限制长度。
// 使用：自动命名与用户指定名称；边界：最多 60 字，去除末尾空格与点号，空值回退“量化产线”。
func SanitizeName(value string) string {
	replacer := strings.NewReplacer("<", "", ">", "", ":", "", "\"", "", "/", "", "\\", "", "|", "", "?", "", "*", "")
	text := replacer.Replace(strings.TrimSpace(value))
	runes := []rune(text)
	if len(runes) > 60 {
		runes = runes[:60]
	}
	text = strings.TrimRight(string(runes), " .\t\r\n")
	if text == "" {
		return "量化产线"
	}
	return text
}
