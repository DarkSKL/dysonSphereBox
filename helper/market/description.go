package market

// 文件职责：核对资源市场富文本、轻量表情及正文图片引用。
// 使用：发布、修订、评价与作者回复前复核。
// 边界：不改写用户 Markdown，媒体归属与审核由服务端最终裁定。

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
)

// emojiToken 职责：匹配论坛表情；使用：轻量文本逻辑计数；边界：未知格式按原字符长度处理。
var emojiToken = regexp.MustCompile(`\[\[emoji:[a-z][a-z0-9_-]{0,23}:[a-z][a-z0-9_-]{0,31}\]\]`)

// styleToken 职责：识别样式开始标记；使用：校验正文上限；边界：不计结束标记。
var styleToken = regexp.MustCompile(`\[\[style:[^\]\r\n]+\]\]`)

// resourceToken 职责：识别图片占位；使用：验证独立成行；边界：代码块仅展示原文。
var resourceToken = regexp.MustCompile(`\[\[resource:([^\]\r\n]*)\]\]`)

// WithContentDefaults 职责：补齐市场内容限额；使用：选图、发布与评价提交共用当前会话配置；边界：仅缺项或非正值使用旧服务端兼容默认值。
func WithContentDefaults(limits api.LimitsDTO) api.LimitsDTO {
	positive := func(value, fallback int) int {
		if value > 0 {
			return value
		}
		return fallback
	}
	limits.MaxDescriptionChars = positive(limits.MaxDescriptionChars, 20000)
	limits.MaxDescriptionImages = positive(limits.MaxDescriptionImages, 9)
	limits.MaxReviewImages = positive(limits.MaxReviewImages, 3)
	limits.MaxDescriptionEmojis = positive(limits.MaxDescriptionEmojis, 60)
	limits.MaxDescriptionStyles = positive(limits.MaxDescriptionStyles, 30)
	limits.MaxSummaryEmojis = positive(limits.MaxSummaryEmojis, 6)
	limits.MaxChangelogEmojis = positive(limits.MaxChangelogEmojis, 15)
	limits.MaxReviewEmojis = positive(limits.MaxReviewEmojis, 12)
	limits.MaxReplyEmojis = positive(limits.MaxReplyEmojis, 8)
	return limits
}

// LogicalTextLength 职责：计算轻量文本逻辑长度；使用：发布版本更新日志预检；边界：合法表情各计一个字。
func LogicalTextLength(text string) int {
	length := utf8.RuneCountInString(text)
	for _, token := range emojiToken.FindAllStringIndex(text, -1) {
		length -= token[1] - token[0] - 1
	}
	return length
}

// ValidLightText 职责：同时检查逻辑长度、原始长度和表情个数；使用：简介、更新日志、评价和作者回复；边界：合法表情计为一个字，不允许正文图片占位。
func ValidLightText(text string, logical, raw, emojis int) bool {
	length := utf8.RuneCountInString(text)
	if length > raw || resourceToken.MatchString(text) {
		return false
	}
	tokens := emojiToken.FindAllStringIndex(text, emojis+1)
	if len(tokens) > emojis {
		return false
	}
	for _, token := range tokens {
		length -= token[1] - token[0] - 1
	}
	return length <= logical
}

// descriptionRefs 职责：提取有效正文中的插图并统计语法；使用：校验发布草稿；边界：忽略反引号、波浪线围栏和缩进代码块。
func descriptionRefs(description string, limits api.LimitsDTO) (map[string]bool, error) {
	refs := make(map[string]bool)
	fence := ""
	emojis, styles := 0, 0
	for _, line := range strings.Split(strings.ReplaceAll(description, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) >= 4 || strings.HasPrefix(trimmed, "\t") {
			continue
		}
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.TrimSpace(strings.TrimLeft(trimmed, fence[:1])) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "\x60\x60\x60") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:1]))]
			continue
		}
		emojis += len(emojiToken.FindAllStringIndex(line, -1))
		styles += len(styleToken.FindAllStringIndex(line, -1))
		if found := resourceToken.FindStringSubmatch(line); found != nil {
			if found[0] != line {
				return nil, Failure("invalid", "正文图片占位符必须独立成行")
			}
			refs[found[1]] = true
		}
	}
	if emojis > limits.MaxDescriptionEmojis || styles > limits.MaxDescriptionStyles {
		return nil, Failure("invalid", fmt.Sprintf("说明最多使用 %d 个表情和 %d 处文字样式", limits.MaxDescriptionEmojis, limits.MaxDescriptionStyles))
	}
	return refs, nil
}

// ValidateDescription 职责：验证新图槽位和原图编号的一一绑定；使用：市场工作台提交前；边界：修订可移除旧图，新建不可引用服务器媒体。
func ValidateDescription(meta api.PublishMeta, images []PublishImageInput, existing []api.MediaDTO, limits api.LimitsDTO) error {
	if len(images) > limits.MaxDescriptionImages {
		return Failure("invalid", fmt.Sprintf("资源说明最多附加 %d 张图片", limits.MaxDescriptionImages))
	}
	refs, err := descriptionRefs(meta.Description, limits)
	if err != nil {
		return err
	}
	if len(refs) > limits.MaxDescriptionImages {
		return Failure("invalid", fmt.Sprintf("正文引用的不同图片不能超过 %d 张", limits.MaxDescriptionImages))
	}
	for _, img := range images {
		// 允许 image10 等多位编号，同时拒绝前导零、负号及超过当前配置的槽位。
		index, err := strconv.Atoi(strings.TrimPrefix(img.Slot, "image"))
		if err != nil || index < 1 || index > limits.MaxDescriptionImages || img.Slot != "image"+strconv.Itoa(index) || !refs[img.Slot] {
			return Failure("invalid", "请检查正文插图槽位，不能重复或上传未引用的图片")
		}
		delete(refs, img.Slot)
	}
	for _, img := range existing {
		if img.ID > 0 {
			delete(refs, strconv.FormatUint(uint64(img.ID), 10))
		}
	}
	if len(refs) > 0 {
		return Failure("invalid", fmt.Sprintf("正文中有 %d 个未绑定的图片占位，请重新附加或移除", len(refs)))
	}
	return nil
}
