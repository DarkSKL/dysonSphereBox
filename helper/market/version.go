package market

// 文件职责：提供市场资源版本号解析、大小比较以及已上架资源修订/发新版的前置校验辅助逻辑。
// 使用：由 MarketService.UpdateResource 在上传前调用，与 Slim 服务端及前端工作台保持一致的版本判定规则。
// 边界：仅做纯计算与本机常规文件摘要校验，不发起网络请求、不写入持久化状态。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"

	api "DysonSphereBox/apiDefinition/market"
)

// VersionChangeKind 职责：枚举修订提交版本号相对于当前线上及历史版本的比较结果；使用：区分原地修订、发布新版本与非法版本拦截；边界：仅用于已上架资源的版本判定。
type VersionChangeKind uint8

// 版本比较结果枚举；使用：EvaluateVersionChange 返回值与调用方分支路由；边界：与前端及服务端版本比较语义严格一致。
const (
	// VersionSame 职责：表示提交版本号与当前线上版本归一化后完全一致；使用：允许仅改说明或原地覆盖当前版本文件；边界：不触发新版本增量。
	VersionSame VersionChangeKind = iota
	// VersionHigher 职责：表示提交版本号严格高于当前线上版本且未重复历史版本；使用：自动进入发布新版本校验链路；边界：需同时提供不同内容的新文件/编码及更新日志。
	VersionHigher
	// VersionLower 职责：表示提交版本号低于当前线上版本；使用：阻断提交并提示版本过低；边界：不允许版本回退。
	VersionLower
	// VersionEquivalent 职责：表示提交版本号写法不同但数值语义与当前线上版本等效（如 1.0 与 1.0.0）；使用：阻断提交避免歧义版本；边界：需保持原写法或提高版本号。
	VersionEquivalent
	// VersionDuplicate 职责：表示提交版本号与可见历史版本重复；使用：阻断提交避免版本冲突；边界：不检查待审或已驳回修订。
	VersionDuplicate
	// VersionEmpty 职责：表示在当前线上版本非空时提交了空版本号；使用：阻断提交并要求填写版本号；边界：仅针对已上架资源。
	VersionEmpty
	// VersionInvalid 职责：表示提交版本号无法解析为合法可比较格式；使用：阻断提交并提示规范版本格式；边界：同版本原样保留时走 VersionSame。
	VersionInvalid
)

// parsedVersion 职责：保存剥离前导 v 与构建元数据后的主数字段及预发布标识列表；使用：内部版本大小比较；边界：所有数字段仅含 ASCII 数字字符。
type parsedVersion struct {
	core []string
	pre  []string
}

// isAllDigits 职责：检查字符串是否全部由非空 ASCII 数字构成；使用：校验主版本段和数字型预发布标识；边界：空串返回 false。
func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// isPreReleaseIdent 职责：校验 SemVer 预发布段标识合法性；使用：parseComparableVersion 解析 `-` 后的点分标识；边界：仅允许小写字母、数字与连字符。
func isPreReleaseIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || c == '-') {
			return false
		}
	}
	return true
}

// parseComparableVersion 职责：按市场协议将版本号解析为可比较结构；使用：EvaluateVersionChange 进行大小比较；边界：忽略 `+` 后构建元数据但拒绝空构建段或非法段。
func parseComparableVersion(raw string) (parsedVersion, bool) {
	s := NormalizeVersionLabel(raw)
	if s == "" {
		return parsedVersion{}, false
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		if idx == len(s)-1 {
			return parsedVersion{}, false
		}
		s = s[:idx]
	}
	corePart := s
	var pre []string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		corePart = s[:idx]
		prePart := s[idx+1:]
		if prePart == "" {
			return parsedVersion{}, false
		}
		parts := strings.Split(prePart, ".")
		for _, part := range parts {
			if !isPreReleaseIdent(part) {
				return parsedVersion{}, false
			}
		}
		pre = parts
	}
	core := strings.Split(corePart, ".")
	if len(core) == 0 {
		return parsedVersion{}, false
	}
	for _, seg := range core {
		if !isAllDigits(seg) {
			return parsedVersion{}, false
		}
	}
	return parsedVersion{core: core, pre: pre}, true
}

// compareUnsignedIntStr 职责：无溢出比较两个非负十进制数字字符串的大小；使用：比较主版本段及纯数字预发布段；边界：自动忽略前导零。
func compareUnsignedIntStr(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if a == "" {
		a = "0"
	}
	if b == "" {
		b = "0"
	}
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// compareComparableVersions 职责：按 SemVer 优先级规则比较两个已解析版本号；使用：判定新填写版本号是否高于当前线上版本；边界：缺少的主数字段按 0 补齐，正式版高于预发布版。
func compareComparableVersions(a, b parsedVersion) int {
	n := max(len(a.core), len(b.core))
	for i := 0; i < n; i++ {
		ai, bi := "0", "0"
		if i < len(a.core) {
			ai = a.core[i]
		}
		if i < len(b.core) {
			bi = b.core[i]
		}
		if cmp := compareUnsignedIntStr(ai, bi); cmp != 0 {
			return cmp
		}
	}
	if len(a.pre) == 0 && len(b.pre) == 0 {
		return 0
	}
	if len(a.pre) == 0 {
		return 1
	}
	if len(b.pre) == 0 {
		return -1
	}
	m := min(len(a.pre), len(b.pre))
	for i := 0; i < m; i++ {
		ai, bi := a.pre[i], b.pre[i]
		aNum, bNum := isAllDigits(ai), isAllDigits(bi)
		switch {
		case aNum && bNum:
			if cmp := compareUnsignedIntStr(ai, bi); cmp != 0 {
				return cmp
			}
		case aNum != bNum:
			if aNum {
				return -1
			}
			return 1
		default:
			if cmp := strings.Compare(ai, bi); cmp != 0 {
				return cmp
			}
		}
	}
	if len(a.pre) < len(b.pre) {
		return -1
	}
	if len(a.pre) > len(b.pre) {
		return 1
	}
	return 0
}

// EvaluateVersionChange 职责：比较提交版本号与当前线上版本及历史版本集合；使用：桌面端前置校验与发版分流；边界：旧资源当前版本无法解析且新版本格式合法且未重复时放行为 VersionHigher。
// 逻辑流：1. 归一化判空与同版本短路 => 2. 解析并比对当前线上版本号 => 3. 检查可见历史版本去重 => 4. 返回最终版本变更类型。
func EvaluateVersionChange(candidateRaw, currentRaw string, history []string) VersionChangeKind {
	candNorm := NormalizeVersionLabel(candidateRaw)
	currNorm := NormalizeVersionLabel(currentRaw)
	if candNorm == "" {
		if currNorm == "" {
			return VersionSame
		}
		return VersionEmpty
	}
	if candNorm == currNorm {
		return VersionSame
	}
	candVer, candOK := parseComparableVersion(candidateRaw)
	if !candOK {
		return VersionInvalid
	}
	if currVer, currOK := parseComparableVersion(currentRaw); currOK {
		switch cmp := compareComparableVersions(candVer, currVer); {
		case cmp < 0:
			return VersionLower
		case cmp == 0:
			return VersionEquivalent
		}
	}
	for _, label := range history {
		hNorm := NormalizeVersionLabel(label)
		if hNorm != "" && hNorm != currNorm && hNorm == candNorm {
			return VersionDuplicate
		}
	}
	return VersionHigher
}

// ValidatePublishedRevision 职责：在已上架资源提交修订或发布新版本前执行本地预检；使用：由 MarketService.UpdateResource 调用；边界：同版本允许原地覆盖文件或仅改说明，高版本强制校验新文件、SHA-256 去重与更新日志。
// 逻辑流：1. 收集历史版本并评估版本变更 => 2. 同版本直接放行 => 3. 非法/过低/重复版本返回明确业务错误 => 4. 高版本校验文件必填、更新日志与 SHA-256 去重。
func ValidatePublishedRevision(meta api.PublishMeta, filePath string, current api.ResourceDetailDTO) error {
	history := make([]string, 0, len(current.Versions))
	for _, version := range current.Versions {
		history = append(history, version.VersionLabel)
	}
	switch EvaluateVersionChange(meta.VersionLabel, current.VersionLabel, history) {
	case VersionSame:
		return nil
	case VersionEmpty:
		return Failure("invalid", "请填写版本号")
	case VersionInvalid:
		return Failure("invalid", "版本号格式无效，请使用数字版本号（如 1.0.2）或保持当前版本")
	case VersionLower:
		return Failure("versionTooLow", "版本号不能低于当前线上版本")
	case VersionEquivalent:
		return Failure("duplicateVersion", "版本号与当前线上版本等效，发布新版本请提高版本号")
	case VersionDuplicate:
		return Failure("duplicateVersion", "新版本号不能与历史版本重复")
	case VersionHigher:
		trimmedPath := strings.TrimSpace(filePath)
		trimmedCode := strings.TrimSpace(meta.BlueprintCode)
		if trimmedPath == "" && trimmedCode == "" {
			return Failure("fileRequired", "发布新版本需上传新版本文件或粘贴新编码")
		}
		if LogicalTextLength(strings.TrimSpace(meta.Changelog)) < 2 {
			return Failure("changelogRequired", "发布新版本请填写更新日志（至少 2 个字）")
		}
		if trimmedCode != "" {
			normalized, err := InlineCode(meta.ResourceType, trimmedCode)
			if err != nil {
				return err
			}
			actual := sha256.Sum256([]byte(normalized))
			if strings.EqualFold(hex.EncodeToString(actual[:]), current.SHA256) {
				return Failure("duplicateFile", "所填编码内容与当前版本完全相同，无需发布新版本")
			}
			return nil
		}
		info, err := os.Stat(trimmedPath)
		if err == nil && info.Mode().IsRegular() {
			actual, err := FileSHA256(trimmedPath)
			if err == nil && strings.EqualFold(actual, current.SHA256) {
				return Failure("duplicateFile", "所选文件内容与当前版本完全相同，无需发布新版本")
			}
		}
		return nil
	default:
		return Failure("invalid", "版本号校验未通过")
	}
}
