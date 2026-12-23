package packagecheck

// 文件职责：统一普通模组的文件过滤和包内目标冲突检查。
// 使用：资源库、ZIP 预览和安装器各自选定落点后，在写入前登记。
// 边界：只比较包内条目，不决定已有用户文件的覆盖或归属。

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// IsGarbagePath 职责：识别任一层的系统附属文件。使用：遍历时跳过整个垃圾目录。边界：只匹配完整路径段。
func IsGarbagePath(relative string) bool {
	for _, part := range strings.Split(strings.ReplaceAll(relative, "\\", "/"), "/") {
		switch strings.ToLower(part) {
		case "__macosx", ".ds_store", "thumbs.db", "desktop.ini":
			return true
		}
	}
	return false
}

// CheckFramework 职责：阻止框架目录及引导文件被当成普通模组。使用：忽略系统垃圾后、剥离外壳前检查原始路径。
// 边界：允许普通 core 扩展，不因包名包含 BepInExPack 字样而拒绝。
func CheckFramework(relative string, directory bool) error {
	lower := strings.ToLower(strings.ReplaceAll(relative, "\\", "/"))
	folders, base := path.Split(lower)
	if directory {
		folders = lower + "/"
		base = ""
	}
	if strings.Contains("/"+folders, "/bepinexpack/") ||
		base == "winhttp.dll" || base == "doorstop_config.ini" || base == "bepinex.core.dll" ||
		base == "bepinex.preloader.dll" || base == "bepinex.dll" {
		return fmt.Errorf("检测到 BepInEx 框架包或引导文件 %q，请勿作为普通模组上传或导入", relative)
	}
	return nil
}

// Targets 职责：记录同一包中已占用的目标和父目录。使用：每份计划单独 make 后调用 Add。边界：无指纹函数的条目表示目录，不跨包复用。
type Targets map[string]*targetFile

// 职责：保存首份来源证据。使用：仅在重复落点时取指纹。边界：读取失败中止整份计划。
type targetFile struct {
	source string
	digest func() (string, error)
	sum    string
}

// Add 职责：按 Windows 的大小写和分隔符规则识别同一目标，返回是否应保留此文件。
// 使用：传入包内相对目标、原始来源和延迟计算的 SHA-256，目录传 nil，安装器可直接返回已有哈希。
// 边界：相同内容只取第一份，异内容及文件目录冲突返回错误；路径越界仍由调用方校验。
// 逻辑流：登记父目录 => 首次占用直接放行 => 冲突时比较两份内容，保留原始路径供定位。
func (targets Targets) Add(target, source string, digest func() (string, error)) (bool, error) {
	key := strings.ToLower(path.Clean(strings.ReplaceAll(target, "\\", "/")))
	for dir := path.Dir(key); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if previous, ok := targets[dir]; ok {
			if previous.digest != nil {
				return false, fmt.Errorf("包内目标冲突：%q 与 %q 将 %q 同时用作文件和目录", previous.source, source, dir)
			}
			break
		}
		targets[dir] = &targetFile{source: source}
	}
	previous, exists := targets[key]
	if !exists {
		targets[key] = &targetFile{source: source, digest: digest}
		return true, nil
	}
	if previous.digest == nil || digest == nil {
		if previous.digest == nil && digest == nil {
			return false, nil
		}
		return false, fmt.Errorf("包内目标冲突：%q 与 %q 将 %q 同时用作文件和目录", previous.source, source, target)
	}
	if previous.sum == "" {
		sum, err := previous.digest()
		if err != nil {
			return false, fmt.Errorf("无法检查包内文件 %q: %w", previous.source, err)
		}
		previous.sum = sum
	}
	sum, err := digest()
	if err != nil {
		return false, fmt.Errorf("无法检查包内文件 %q: %w", source, err)
	}
	if previous.sum != sum {
		return false, fmt.Errorf("包内目标冲突：%q 与 %q 都映射到 %q，但内容不同，请调整打包结构", previous.source, source, target)
	}
	return false, nil
}

// CheckRelativePath 职责：验证文件路径在 Windows 和其他平台上含义一致。使用：ZIP、手动目录及游戏相对目标。边界：输入使用斜杠分隔。
func CheckRelativePath(name string) error {
	if len(name) > 4096 || !utf8.ValidString(name) || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("无效的相对文件路径：%q", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part != strings.TrimRight(part, ". ") || strings.ContainsAny(part, "<>:\"\\|?*") ||
			strings.IndexFunc(part, unicode.IsControl) >= 0 || windowsAlias(part) {
			return fmt.Errorf("无效或有别名的文件路径：%q", name)
		}
	}
	return nil
}

// 职责：识别 Win32 设备名和可能的 8.3 短名。使用：逐段路径预检。边界：检查针对文件名首段而非整个路径。
func windowsAlias(part string) bool {
	stem, _, _ := strings.Cut(strings.ToUpper(part), ".")
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if suffix := strings.TrimPrefix(strings.TrimPrefix(stem, "COM"), "LPT"); suffix != stem &&
		strings.Contains("0123456789¹²³", suffix) && len([]rune(suffix)) == 1 {
		return true
	}
	base, suffix, short := strings.Cut(stem, "~")
	return short && len(stem) <= 8 && base != "" && suffix != "" && strings.IndexFunc(suffix, func(r rune) bool {
		return r < '0' || r > '9'
	}) < 0
}
