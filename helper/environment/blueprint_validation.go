package environment

// 文件职责：在蓝图写入与上传前区分可解析编码和普通说明。
// 使用：蓝图库、球壳库和市场文件预检共用有界文本读取。
// 边界：保留合法说明的原始字节，不替换预览器的版本兼容规则。

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/sphereblueprint"
)

// ValidateBlueprintText 职责：复用详情解析器校验蓝图正文；使用：粘贴、文件和合集导入。
// 边界：返回 factory 或 sphere 表示可解析，空类别表示可保存的说明。带蓝图前缀但解析失败时返回错误。
func ValidateBlueprintText(text string) (string, error) {
	clean := stripUTF8BOMAndSpace(text)
	if strings.HasPrefix(clean, "DYBP:") {
		if _, err := NormalizeShellCode(text); err != nil {
			return "", err
		}
		return "sphere", nil
	}
	if len(text) > blueprint.MaxTextBytes {
		return "", fmt.Errorf("蓝图文本超过 8 MiB")
	}
	if clean == "" || !utf8.ValidString(clean) || strings.ContainsRune(clean, 0) {
		return "", fmt.Errorf("蓝图或说明必须为非空 UTF-8 文本")
	}
	if strings.HasPrefix(clean, "BLUEPRINT:") {
		if _, err := ParseBlueprintCode(clean); err != nil {
			return "", err
		}
		return "factory", nil
	}
	return "", nil
}

// ReadBlueprintTextFile 职责：读取普通蓝图或球壳文件的原文；使用：来源预检与详情。
// 边界：保留 BOM 和空白，只有以 DYBP: 开头的文件适用球壳上限。
func ReadBlueprintTextFile(path string) (string, error) {
	return readBlueprintResourceText(path, false)
}

// readBlueprintResourceText 职责：按资源种类限量读取原文；使用：入库、列表和预览。
// 边界：球壳专用入口按球壳上限读取，混合蓝图库先确认类型，读取期间文件变化时拒绝。
func readBlueprintResourceText(path string, shellOnly bool) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("请选择普通的蓝图文本文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		return "", fmt.Errorf("蓝图文件已变化，请重新选择")
	}
	isShell := shellOnly
	if !isShell && info.Size() > blueprint.MaxTextBytes {
		isShell, err = hasShellFilePrefix(io.NewSectionReader(file, 0, sphereblueprint.MaxTextBytes))
		if err != nil {
			return "", err
		}
	}
	limit, label := int64(blueprint.MaxTextBytes), "蓝图"
	if isShell {
		limit, label = sphereblueprint.MaxTextBytes, "球壳蓝图"
	}
	if info.Size() > limit {
		return "", fmt.Errorf("%s文本超过 %d MiB", label, limit>>20)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return "", err
	}
	if int64(len(data)) > limit {
		return "", fmt.Errorf("%s文本超过 %d MiB", label, limit>>20)
	}
	current, err = file.Stat()
	if err != nil || int64(len(data)) != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return "", fmt.Errorf("蓝图文件已变化，请重新选择")
	}
	return string(data), nil
}

// hasShellFilePrefix 职责：识别可能超过建筑上限的球壳文件；使用：读取混合蓝图库。
// 边界：只扫描前导空白、一个 BOM 和 DYBP 前缀，调用方限制扫描范围。
func hasShellFilePrefix(source io.Reader) (bool, error) {
	reader := bufio.NewReader(source)
	bomSeen := false
	for {
		r, _, err := reader.ReadRune()
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if unicode.IsSpace(r) {
			continue
		}
		if r == '\uFEFF' && !bomSeen {
			bomSeen = true
			continue
		}
		if r != 'D' {
			return false, nil
		}
		suffix, err := reader.Peek(len("YBP:"))
		if err != nil && err != io.EOF {
			return false, err
		}
		return string(suffix) == "YBP:", nil
	}
}

// ValidateBlueprintFile 职责：校验文件并返回其类别和原文摘要；使用：本机放入蓝图库和市场预检。
// 边界：空类别是合法说明，摘要用于核对后续写入的字节，错误时不返回可用摘要。
func ValidateBlueprintFile(path string) (kind, digest string, err error) {
	text, err := ReadBlueprintTextFile(path)
	if err != nil {
		return "", "", err
	}
	kind, err = ValidateBlueprintText(text)
	if err != nil {
		return "", "", err
	}
	return kind, fmt.Sprintf("%x", sha256.Sum256([]byte(text))), nil
}
