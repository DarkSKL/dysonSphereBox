package r2modman

// 文件职责：校验独立 Profile 根和安全相对路径，限制证据文件读取。
// 使用：清单、锁、暂存和恢复共享。
// 边界：不跟随盒子或游戏目录中的链接，不将外部路径当成 Profile 内容。

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	environmentConstant "DysonSphereBox/constant/environment"
)

// ValidateProfile 职责：确认选择的是戴森球计划 profiles 的独立子目录。使用：公开 Profile 入口。边界：拒绝链接别名及无普通 mods.yml 的目录。
func ValidateProfile(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("未选择 r2modman Profile")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("Profile 目录不可用：%w", err)
	}
	rel, err := filepath.Rel(abs, resolved)
	if err != nil || rel != "." {
		return "", fmt.Errorf("Profile 路径包含链接或别名")
	}
	parent := filepath.Dir(abs)
	if !strings.EqualFold(filepath.Base(parent), "profiles") || !strings.EqualFold(filepath.Base(filepath.Dir(parent)), environmentConstant.R2GameDirectory) || !validPackageName(filepath.Base(abs)) {
		return "", fmt.Errorf("请选择 DysonSphereProgram/profiles 下的独立 Profile 目录")
	}
	if err := validateObjectType(abs, true); err != nil {
		return "", err
	}
	// Windows 目录联接可能呈现为 ModeIrregular，EvalSymlinks 不会跟随它。
	for ancestor := parent; ; ancestor = filepath.Dir(ancestor) {
		if err := validateObjectType(ancestor, true); err != nil {
			return "", err
		}
		if filepath.Dir(ancestor) == ancestor {
			break
		}
	}
	manifest, err := safeProfilePath(abs, "mods.yml")
	if err != nil {
		return "", err
	}
	if err := validateObjectType(manifest, false); err != nil {
		return "", err
	}
	return abs, nil
}

// 职责：验证现有端点的普通文件或目录属性。使用：Profile 根、清单和日志验证。边界：不跟随软链接或重解析点。
func validateObjectType(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if directory && info.Mode().Type() == os.ModeDir || !directory && info.Mode().IsRegular() {
		return nil
	}
	return fmt.Errorf("Profile 包含链接或不支持的文件类型：%s", path)
}

// 职责：拒绝越界、路径别名和非目录父级。使用：所有 Profile 内路径。边界：允许缺失路径以便使用排他移动创建目标。
func safeProfilePath(root, relative string) (string, error) {
	relative = filepath.ToSlash(relative)
	if err := validateRelativePath(relative); err != nil {
		return "", err
	}
	current := root
	parts := strings.Split(relative, "/")
	for i, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		typeBits := info.Mode().Type()
		if (typeBits != os.ModeDir && !info.Mode().IsRegular()) || (i < len(parts)-1 && typeBits != os.ModeDir) {
			return "", fmt.Errorf("Profile 包含链接或不支持的文件路径：%s", relative)
		}
	}
	return current, nil
}

// 职责：验证相对路径每一段并限制长度。使用：文件走查和跨重启日志。边界：输入须是斜杠分隔的原始路径，不清洗可疑片段。
func validateRelativePath(name string) error {
	if len(name) > 4096 || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("Profile 路径越界或过长：%q", name)
	}
	for _, part := range strings.Split(name, "/") {
		if !validPackageName(part) {
			return fmt.Errorf("Profile 路径包含别名或无效片段：%q", name)
		}
	}
	return nil
}

// 职责：验证单个 R2 路径段。使用：清单包名、Profile 名字和文件段。边界：禁止 Win32 设备、短名、结尾别名和路径分隔符。
func validPackageName(name string) bool {
	if name == "" || !utf8.ValidString(name) || strings.TrimSpace(name) != name || strings.TrimRight(name, ". ") != name ||
		strings.ContainsAny(name, `/\:<>"|?*`) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	for _, reserved := range []string{"COM", "LPT"} {
		if digit, ok := strings.CutPrefix(stem, reserved); ok && utf8.RuneCountInString(digit) == 1 && strings.Contains("0123456789¹²³", digit) {
			return false
		}
	}
	base, suffix, short := strings.Cut(stem, "~")
	return !short || len(stem) > 8 || base == "" || suffix == "" || strings.IndexFunc(suffix, func(r rune) bool { return r < '0' || r > '9' }) >= 0
}

// 职责：在已校验根目录内读取大小受限的普通文件。使用：清单及恢复日志。边界：核实打开的是检查过的文件，拒绝读取期间已可见的替换。
func readProfileFile(root, relative string, limit int64) ([]byte, error) {
	path, err := safeProfilePath(root, relative)
	if err != nil {
		return nil, err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > limit {
		return nil, fmt.Errorf("Profile 文件类型或大小无效：%s", relative)
	}
	base, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	f, err := base.Open(filepath.FromSlash(relative))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(before, actual) {
		return nil, fmt.Errorf("Profile 文件在读取前变化：%s", relative)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) || before.Size() != int64(len(data)) || !before.ModTime().Equal(after.ModTime()) || int64(len(data)) > limit {
		return nil, fmt.Errorf("Profile 文件在读取期间变化或超限：%s", relative)
	}
	return data, nil
}
