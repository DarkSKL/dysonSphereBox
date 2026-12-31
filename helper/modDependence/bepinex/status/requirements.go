package status

// 文件职责：核验模组声明的 BepInEx 最低版本，并说明无法核实的声明。
// 使用：安装入口确认框架就绪后，在发布模组文件前调用。
// 边界：只读当前游戏目录的核心 DLL 版本资源，不依据 Doorstop 版本，不更新或卸载框架。

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/bepinex"
	"DysonSphereBox/helper/modDependence/bepinex/winver"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"github.com/Masterminds/semver/v3"
)

// CheckRequirements 检查已就绪的 BepInEx 能否满足模组声明。
// 职责：对可比较的 DSP 框架发布版本验证最低要求。
// 使用：传入本次确认的绝对游戏目录和汇总后的框架声明，调用方应展示非空提示。
// 边界：仅在已读到可信版本且低于要求时阻止发布。历史包装或无法判定时给出提示。
func CheckRequirements(gameDir string, requirements []api.RemoteModDependencyDTO) (warning string, err error) {
	return checkRequirements(requirements, func() string { return readCoreFileVersion(gameDir) })
}

// 职责：归并可比较的最低版本及兼容提示；使用：框架核验与定向测试；边界：整批最多读取一次 DLL 版本。
// 逻辑流：识别发布与包装声明 => 选取最高的可比较下限 => 有版本证据时比较，否则发出提示。
func checkRequirements(requirements []api.RemoteModDependencyDTO, readVersion func() string) (string, error) {
	var minimum *semver.Version
	var packaging, unknownRequirement bool
	for _, requirement := range requirements {
		owner, _, version, ok := domain.FrameworkDependency(requirement)
		if !ok {
			continue
		}
		if strings.EqualFold(owner, bepinex.Owner) {
			required := releaseVersion(version)
			if required == nil {
				unknownRequirement = true
			} else if minimum == nil || required.GreaterThan(minimum) {
				minimum = required
			}
		} else {
			packaging = true
		}
	}
	var warnings []string
	if packaging {
		warnings = append(warnings, "检测到历史 BepInExPack 包装版本声明，无法用它核验 BepInEx.dll，请按模组发布说明核对框架兼容性。")
	}
	if unknownRequirement {
		warnings = append(warnings, "模组声明的 BepInEx 版本无法与本机 DLL 比较，请按模组发布说明核对。")
	}
	if minimum != nil {
		raw := readVersion()
		installed := coreReleaseVersion(raw)
		if installed == nil {
			warnings = append(warnings, fmt.Sprintf("无法读取或判定本机 BepInEx.dll 的版本，未能验证最低版本 %s。", minimum))
		} else if installed.LessThan(minimum) {
			return strings.Join(warnings, "\n"), fmt.Errorf(
				"当前 BepInEx.dll 版本 %s，模组要求至少 %s。请关闭游戏并备份现有插件与配置，然后按 Thunderstore 上 xiaoye97-BepInEx %s 或更高版本的发布说明手动更新当前游戏目录的框架文件，再重试安装",
				raw, minimum, minimum)
		}
	}
	return strings.Join(warnings, "\n"), nil
}

// 职责：解析可精确比较的三段正式发布版本；使用：源包声明和核心 DLL 版本；边界：预发布和附加标记由兼容提示处理。
func releaseVersion(value string) *semver.Version {
	version, err := semver.StrictNewVersion(value)
	if err != nil || version.Prerelease() != "" || version.Metadata() != "" {
		return nil
	}
	return version
}

// 职责：把 PE 文件版本映射到发布版；使用：核验 BepInEx.dll；边界：第四段数字是同一发布版的修订号，不能补偿前三段的版本落后。
func coreReleaseVersion(value string) *semver.Version {
	if strings.Count(value, ".") == 3 {
		lastDot := strings.LastIndexByte(value, '.')
		if _, err := strconv.ParseUint(value[lastDot+1:], 10, 16); err != nil {
			return nil
		}
		value = value[:lastDot]
	}
	version := releaseVersion(value)
	if version != nil && version.String() == "0.0.0" {
		return nil
	}
	return version
}

// 职责：读取已选游戏目录中普通核心 DLL 的 PE 文件版本；使用：最低版本核验；边界：路径、对象或版本不明时返回空串。
func readCoreFileVersion(gameDir string) string {
	if !filepath.IsAbs(gameDir) {
		return ""
	}
	path := filepath.Join(gameDir, "BepInEx", "core", "BepInEx.dll")
	real, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(path, real) {
		return ""
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return winver.ReadWindowsFileVersion(path)
}
