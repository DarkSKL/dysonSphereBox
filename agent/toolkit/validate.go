package toolkit

// 文件职责：归一化工具参数并生成一致的字段错误。使用：领域适配器按业务顺序组合。边界：不读配置，不校验业务资源是否存在。

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// TrimText 职责：清洗文本并按字符限制长度。使用：关键词或资源标识。边界：非正上限表示不设长度限制。
func TrimText(raw, field string, required bool, maxRunes int) (string, error) {
	v := strings.TrimSpace(raw)
	if required && v == "" {
		return "", fmt.Errorf("%s 不能为空", field)
	}
	if maxRunes > 0 && utf8.RuneCountInString(v) > maxRunes {
		return "", fmt.Errorf("%s 不能超过 %d 个字符", field, maxRunes)
	}
	return v, nil
}

// NormalizePage 职责：处理从一开始的分页。使用：零值采用首屏和默认条数。边界：负数和越界值直接拒绝。
func NormalizePage(page, pageSize, defaultSize, maxSize int) (int, int, error) {
	if page < 0 {
		return 0, 0, fmt.Errorf("page 必须大于 0")
	}
	size, err := BoundedLimit(pageSize, defaultSize, maxSize, "pageSize")
	if err != nil {
		return 0, 0, err
	}
	return max(1, page), size, nil
}

// OneOf 职责：按原顺序校验闭集枚举。使用：空值取默认值，默认值也为空时允许省略。边界：不改变大小写。
func OneOf(raw, defaultVal, field string, allowed ...string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		v = defaultVal
	}
	if v == "" || slices.Contains(allowed, v) {
		return v, nil
	}
	options := strings.Join(allowed, "、")
	if n := len(allowed); n > 1 {
		options = strings.Join(allowed[:n-1], "、") + " 或 " + allowed[n-1]
	}
	return "", fmt.Errorf("%s 必须为 %s", field, options)
}

// PositiveUint 职责：校验无符号标识。使用：主键类参数。边界：不查询数据库。
func PositiveUint(val uint, field string) error {
	if val == 0 {
		return fmt.Errorf("%s 必须为正整数", field)
	}
	return nil
}

// PositiveInt64 职责：校验有符号标识。使用：要求正数的参数。边界：不接受零或负数。
func PositiveInt64(val int64, field string) error {
	if val <= 0 {
		return fmt.Errorf("%s 必须为正整数", field)
	}
	return nil
}

// BoundedLimit 职责：应用条数默认值并核对正数上限。使用：查询和分页。边界：不静默缩小用户请求。
func BoundedLimit(val, defaultVal, maxVal int, field string) (int, error) {
	if val == 0 {
		val = defaultVal
	}
	if val < 1 || val > maxVal {
		return 0, fmt.Errorf("%s 必须在 1 到 %d 之间", field, maxVal)
	}
	return val, nil
}
