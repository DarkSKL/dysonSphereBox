package forum

// 文件职责：对主帖富交互载荷进行本地前置校验。
// 使用：发帖与改帖；边界：正文 Markdown 绑定、旧记录归属及答题锁定由服务端裁决。

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"

	"golang.org/x/net/idna"
)

// 新建槽位与域名数字段的格式规则。使用：发布校验；边界：旧数字 ID 由服务端核验。
var (
	// embedSlotPattern 职责：识别网页新槽位；使用：发布校验；边界：不接受前导零。
	embedSlotPattern = regexp.MustCompile("^embed[1-9][0-9]{0,5}$")
	// surveySlotPattern 职责：识别收集表新槽位；使用：发布校验；边界：不接受数字旧 ID。
	surveySlotPattern = regexp.MustCompile("^survey[1-9][0-9]{0,5}$")
	// digitHostLabel 职责：识别数字末级域名；使用：过滤 IP 写法；边界：仅比较 ASCII 字符。
	digitHostLabel = regexp.MustCompile("^(?:[0-9]+|0x[0-9a-f]*)$")
	// surveyOptionKey 职责：校验选项稳定键；使用：收集表发布；边界：仅允许 ASCII 标识符。
	surveyOptionKey = regexp.MustCompile("^[a-zA-Z0-9_-]{1,32}$")
)

// ValidateEmbedURL 职责：执行公网 HTTPS 地址校验；使用：发布网页块前清理地址；边界：只验证字面地址，不访问网络。
func ValidateEmbedURL(raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	invalid := func() (string, error) {
		return "", InvalidInput("内联网页须使用有效的公网 HTTPS 地址")
	}
	if len(clean) == 0 || len(clean) > 2048 || !strings.HasPrefix(clean, "https://") ||
		strings.ContainsFunc(clean, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return invalid()
	}
	u, err := url.Parse(clean)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return invalid()
	}
	host := strings.ToLower(u.Hostname())
	if _, err := netip.ParseAddr(host); err == nil {
		return invalid()
	}
	host, err = idna.Lookup.ToASCII(host)
	if err != nil {
		return invalid()
	}
	dot := strings.LastIndexByte(host, '.')
	if dot <= 0 || dot == len(host)-1 || host[0] == '.' || strings.Contains(host, "..") || digitHostLabel.MatchString(host[dot+1:]) {
		return invalid()
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".localdomain", ".home.arpa", ".lan"} {
		if strings.HasSuffix(host, suffix) {
			return invalid()
		}
	}
	if host == "home.arpa" {
		return invalid()
	}
	return clean, nil
}

// ValidateRichPublication 职责：检查主帖新增网页、收集表及更新参数；使用：构造 multipart 前调用；边界：旧块和现有作答由服务端核验。
// 逻辑流：1. 检查格式与上限 => 2. 校验新槽位及配置 => 3. 校验更新 ID 和可选字段。
func ValidateRichPublication(payload *api.PublicationPayload, limits api.PostLimits) error {
	total := len(payload.Embeds) + len(payload.Surveys) + len(payload.SurveyUpdates)
	if total == 0 {
		return nil
	}
	if payload.BodyFormat != "markdown" {
		return InvalidInput("网页和收集表仅支持 Markdown 主帖")
	}
	if len(payload.Embeds) > limits.MaxEmbeds || len(payload.Surveys)+len(payload.SurveyUpdates) > limits.MaxSurveys {
		return InvalidInput("网页或收集表数量超过上限")
	}
	seen := make(map[string]bool, len(payload.Embeds)+len(payload.Surveys))
	for i, item := range payload.Embeds {
		if !embedSlotPattern.MatchString(item.Slot) || seen[item.Slot] {
			return InvalidInput("内联网页槽位无效或重复")
		}
		seen[item.Slot] = true
		clean, err := ValidateEmbedURL(item.URL)
		if err != nil {
			return err
		}
		if !validRichText(item.Title, 120) ||
			(item.WidthMode != "full" && item.WidthMode != "compact" && item.WidthMode != "ratio16x9") ||
			item.Height < 240 || item.Height > 1200 {
			return InvalidInput("内联网页标题或尺寸无效")
		}
		payload.Embeds[i].URL = clean
	}
	for _, item := range payload.Surveys {
		if !surveySlotPattern.MatchString(item.Slot) || seen[item.Slot] {
			return InvalidInput("收集表槽位无效或重复")
		}
		seen[item.Slot] = true
		title := strings.TrimSpace(item.Title)
		if title == "" || !validRichText(item.Title, 120) || !validRichText(item.Description, 500) ||
			(item.DefaultChart != "" && !validSurveyChart(item.DefaultChart)) || (item.ResultVisibility != "" && !validSurveyVisibility(item.ResultVisibility)) || !validSurveyDeadline(item.Deadline) {
			return InvalidInput("收集表标题、说明、图表、可见性或截止时间无效")
		}
		if !validSurveyOptions(item.Options) || !validSurveyShape(item.QuestionType, item.MaxChoices, len(item.Options)) {
			return InvalidInput("收集表题型、选项或选择数量无效")
		}
	}
	updated := make(map[uint]bool, len(payload.SurveyUpdates))
	for _, item := range payload.SurveyUpdates {
		if item.ID == 0 || updated[item.ID] {
			return InvalidInput("收集表更新编号无效或重复")
		}
		updated[item.ID] = true
		if (item.Title != nil && (strings.TrimSpace(*item.Title) == "" || !validRichText(*item.Title, 120))) ||
			(item.Description != nil && !validRichText(*item.Description, 500)) ||
			(item.DefaultChart != nil && !validSurveyChart(*item.DefaultChart)) ||
			(item.ResultVisibility != nil && !validSurveyVisibility(*item.ResultVisibility)) ||
			(item.State != nil && *item.State != "visible" && *item.State != "closed") ||
			!validSurveyDeadline(item.Deadline) {
			return InvalidInput("收集表更新内容无效")
		}
		if item.Options != nil && !validSurveyOptions(item.Options) {
			return InvalidInput("收集表选项无效")
		}
		if item.QuestionType != nil && *item.QuestionType != "single" && *item.QuestionType != "multi" && *item.QuestionType != "numeric" {
			return InvalidInput("收集表题型无效")
		}
		if item.MaxChoices != nil && (*item.MaxChoices < 0 || *item.MaxChoices > 20) {
			return InvalidInput("收集表选择数量无效")
		}
		if item.QuestionType != nil && item.MaxChoices != nil && item.Options != nil && !validSurveyShape(*item.QuestionType, *item.MaxChoices, len(item.Options)) {
			return InvalidInput("收集表题型与选择数量不匹配")
		}
	}
	return nil
}

// validSurveyShape 职责：检查题型与选择限制；使用：完整配置；边界：多选零表示不限。
func validSurveyShape(kind string, maxChoices, options int) bool {
	switch kind {
	case "single", "numeric":
		return maxChoices == 1
	case "multi":
		return maxChoices == 0 || (maxChoices >= 2 && maxChoices <= options)
	default:
		return false
	}
}

// validSurveyOptions 职责：检查选项数量、键和文本；使用：新建及更新；边界：服务端负责校验选项与作答锁定。
func validSurveyOptions(options []api.SurveyOption) bool {
	if len(options) < 2 || len(options) > 20 {
		return false
	}
	seen := make(map[string]bool, len(options))
	for _, option := range options {
		if !surveyOptionKey.MatchString(option.Key) || seen[option.Key] || strings.TrimSpace(option.Label) == "" || !validRichText(option.Label, 60) {
			return false
		}
		seen[option.Key] = true
	}
	return true
}

// validSurveyChart 职责：检查图表枚举；使用：新建及更新；边界：仅接受协议的三种图表。
func validSurveyChart(value string) bool {
	return value == "pie" || value == "line" || value == "bar"
}

// validSurveyVisibility 职责：检查可见性枚举；使用：新建及更新；边界：允许全员或答后公开。
func validSurveyVisibility(value string) bool {
	return value == "always" || value == "afterSubmit"
}

// validSurveyDeadline 职责：检查截止时间格式；使用：新建及更新；边界：缺省或 null 不携带时间。
func validSurveyDeadline(value *string) bool {
	if value == nil {
		return true
	}
	_, err := time.Parse(time.RFC3339, *value)
	return err == nil
}

// validRichText 职责：检查标题和说明的原始文本；使用：网页和收集表提交校验；边界：长度按字符且不接受空字节。
func validRichText(value string, limit int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit && !strings.ContainsRune(value, 0)
}
