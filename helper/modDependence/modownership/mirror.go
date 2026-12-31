package modownership

// 文件职责：限定游戏文件回写时可修改的便携模组库范围。
// 使用：计划、同卷暂存及重启恢复共用相同路径证据。
// 边界：每条日志仅允许修改一个库项的文件，已变更的便携库位置不可复用。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
)

// mirrorScope 职责：记录回写的库根及库项；使用：物理日志保留镜像坐标；边界：数据根变化时必须切回原便携库。
type mirrorScope struct {
	// Root 职责：绑定原便携库根；使用：同卷暂存及恢复；边界：每次写入前核对当前解析结果。
	Root string `json:"root"`
	// Entry 职责：限定库项路径；使用：区分单 DLL 或目录文件；边界：相对 Root，不能指向暂存路径。
	Entry string `json:"entry"`
}

// newMirrorScope 职责：为现有库项建立回写坐标；使用：双向修复预检的游戏到库方向；边界：要求库项位于便携模组库内，允许镜像文件缺失。
func newMirrorScope(library string) (*mirrorScope, error) {
	base, err := ownershipDataRoot()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(base, "plugins")
	rel, err := filepath.Rel(root, library)
	if err != nil || !filepath.IsAbs(library) || !validMirrorPath(rel) {
		return nil, fmt.Errorf("镜像库项越界：%s", library)
	}
	return &mirrorScope{Root: root, Entry: filepath.ToSlash(rel)}, nil
}

// validMirrorPath 职责：校验库内的相对路径字面；使用：创建及读取日志；边界：拒绝设备名、路径穿越、模糊路径及一级模组暂存名。
func validMirrorPath(path string) bool {
	slash := filepath.ToSlash(path)
	if !filepath.IsLocal(path) || !fs.ValidPath(slash) || slash == "." || strings.ContainsAny(slash, ":\\\x00") {
		return false
	}
	first, _, _ := strings.Cut(slash, "/")
	if environment.IsModStagingName(first) {
		return false
	}
	for _, part := range strings.Split(slash, "/") {
		if strings.TrimRight(part, ". ") != part {
			return false
		}
	}
	return true
}

// relative 职责：核对目标坐标属于同一库项；使用：规划、发布和恢复；边界：单 DLL 可以与库项路径相同，目录只能修改内部文件。
func (m *mirrorScope) relative(target string) (string, error) {
	rel, err := filepath.Rel(m.Root, target)
	if err == nil && filepath.IsAbs(target) && validMirrorPath(rel) {
		entry := filepath.Join(m.Root, m.Entry)
		if paths.Equal(entry, target) && strings.EqualFold(filepath.Ext(entry), ".dll") ||
			strings.HasPrefix(paths.NormalizeForCompare(target), paths.NormalizeForCompare(entry)+"/") {
			return filepath.ToSlash(rel), nil
		}
	}
	return "", fmt.Errorf("镜像文件越出库项范围：%s", target)
}

// checkRoot 职责：确认便携模组库仍在日志原位置；使用：回写、回滚和清理；边界：不能将旧库的日志应用到新的应用目录。
func (m *mirrorScope) checkRoot() error {
	base, err := ownershipDataRoot()
	if err != nil {
		return err
	}
	if !paths.Equal(m.Root, filepath.Join(base, "plugins")) {
		return fmt.Errorf("便携模组库位置已变化，请切回原库目录 %s 再重试", m.Root)
	}
	if err := checkChain(base, m.Root); err != nil {
		if errors.Is(err, errTargetDirectory) {
			return nil
		}
		return err
	}
	if _, err := os.Lstat(m.Root); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return fmt.Errorf("便携模组库根不是目录：%s", m.Root)
}

// storageRoot 职责：返回本次发布和暂存所在的卷根；使用：镜像与游戏共享的日志操作；边界：游戏配置根仍由 Root 单独绑定。
func (j *journal) storageRoot() string {
	if j.Mirror != nil {
		return j.Mirror.Root
	}
	return j.Root
}

// relativeTarget 职责：核验目标坐标及目录链；使用：发布、撤销和提交复核；边界：库内路径和游戏路径遵循各自保护规则。
func (j *journal) relativeTarget(target string) (string, error) {
	if j.Mirror == nil {
		return Relative(j.Root, target)
	}
	rel, err := j.Mirror.relative(target)
	if err != nil {
		return "", err
	}
	return rel, checkChain(j.Mirror.Root, target)
}

// configTarget 职责：识别本次事务保护的游戏配置；使用：日志预检和撤销；边界：镜像计划预先排除对应游戏目标为配置的记录。
func (j *journal) configTarget(path string) bool {
	return j.Mirror == nil && IsConfig(path)
}
