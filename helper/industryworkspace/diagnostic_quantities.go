package industryworkspace

// 文件职责：为已有的诊断文字提供与数量字段相同的玩家显示。
// 使用：仅在 PlayerIssue 构造展示副本时调用。边界：日志、配方求解、验收、玩家输入和时间功率字段均不经过这里。

import (
	"regexp"
	"strconv"
	"strings"

	"DysonSphereBox/helper/industryplan"
)

const diagnosticNumber = `[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?`

// 只识别后端固定文案的词组和单位，避免把外供上限、星号、机器名称中的数字或秒数一起取整。
var diagnosticDemand = regexp.MustCompile(`(全线需要 |缺少 |缺口为 |试排中实接的[^，。]+供应缺 |供应仍缺 |当前配方需要 |仍缺 |至少需要 |缺口至少约 |尚缺 |所需 )(` + diagnosticNumber + `)( 件[^，。 ]*?/分(?:钟)?| 个临界光子/分钟| 架无人机| 煤/min)`)
var diagnosticStorage = regexp.MustCompile(`(还有 )(` + diagnosticNumber + `)( 件/分钟无法入库)`)
var diagnosticItemRate = regexp.MustCompile(`( )(` + diagnosticNumber + `)( 件/分(?:钟)?)`)

// playerDiagnosticQuantities 仅格式化有明确来源和用途的诊断数值，不推断其它消息中的数字。
func playerDiagnosticQuantities(message string) string {
	if !strings.ContainsAny(message, "0123456789") {
		return message
	}
	render := func(text string, pattern *regexp.Regexp) string {
		return pattern.ReplaceAllStringFunc(text, func(part string) string {
			s := pattern.FindStringSubmatch(part)
			v, err := strconv.ParseFloat(s[2], 64)
			if err != nil {
				return part
			}
			return s[1] + industryplan.DemandText(v) + s[3]
		})
	}
	// 矿区理论上限和光子可用能力沿用原始值。词组外的上限、功率和额定批量同样不参与取整。
	message = render(message, diagnosticDemand)
	message = render(message, diagnosticStorage)
	switch {
	case strings.HasPrefix(message, "本地无人机持续用电已预留 "), strings.Contains(message, "已装配 ") && strings.Contains(message, "。持续负荷见最终供电表"):
		message = render(message, diagnosticItemRate)
	case strings.HasPrefix(message, "副产物加工第 "):
		// 只把试排报价视作本档需求。退件原因中的明确缺口已单独处理。
		if stage, why, ok := strings.Cut(message, "未通过，"); ok {
			message = render(stage, diagnosticItemRate) + "未通过，" + why
		}
	}
	return message
}
