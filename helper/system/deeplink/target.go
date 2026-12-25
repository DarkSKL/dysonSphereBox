package deeplink

// 文件职责：识别启动参数中的论坛和资源市场分享深链。
// 使用：Wails 冷启动、单实例回调及短码入口。
// 边界：不解码 URL 组件，不接受查询串、片段或任意其他路径。

import (
	"regexp"
	"strings"
)

const scheme = "dsbox://"

var shareCodePattern = regexp.MustCompile(`^[A-Za-z0-9]{8}$`)

// Target 职责：交付通过白名单的深链；使用：桌面事件按类型分发；边界：不保留原始参数。
type Target struct {
	// Kind 职责：区分目标；使用：选择论坛或市场；边界：仅 forum、market。
	Kind string `json:"kind"`
	// ShareCode 职责：定位分享；使用：服务端解析；边界：保留大小写。
	ShareCode string `json:"shareCode"`
}

// ValidShareCode 校验冻结协议 v1 的 8 位 Base62 短码；保留大小写。
func ValidShareCode(code string) bool {
	return shareCodePattern.MatchString(code)
}

// Parse 职责：验证分享 URI；使用：冷启动和二次唤起；边界：仅放宽协议头大小写。
func Parse(argument string) *Target {
	if len(argument) < len(scheme) || !strings.EqualFold(argument[:len(scheme)], scheme) {
		return nil
	}
	kind, code, matched := strings.Cut(argument[len(scheme):], "/share/")
	if !matched || !ValidShareCode(code) || (kind != "community" && kind != "market") {
		return nil
	}
	if kind == "community" {
		kind = "forum"
	}
	return &Target{Kind: kind, ShareCode: code}
}

// FirstTarget 提取参数中的首个合法目标，并通过回调报告每个非法 URI 的参数位置。
// 使用：桌面启动缓冲与诊断；边界：普通命令行参数不视为 URI，不传递原始文本。
func FirstTarget(args []string, warn func(position int)) *Target {
	var first *Target
	for index, argument := range args {
		if target := Parse(argument); target != nil {
			if first == nil {
				first = target
			}
			continue
		}
		schemeName, _, _ := strings.Cut(argument, ":")
		if strings.EqualFold(schemeName, "dsbox") || strings.Contains(argument, "://") {
			warn(index + 1)
		}
	}
	return first
}

// protocolCommand 构造 Windows 协议处理命令；引号保留带空格路径及单个 URI 参数。
func protocolCommand(exePath string) string {
	return `"` + exePath + `" "%1"`
}
