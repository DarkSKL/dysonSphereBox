package pathops

// 文件职责：处理资源迁移中的同路径判断、改名及逆序还原。
// 使用：蓝图库改名和游戏侧大小写迁移共用。
// 边界：仅大小写改名保持两步操作及原始失败顺序，目标归属由调用方检查。

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/fileops"
)

// RenameStep 描述蓝图迁移过程中执行过的单次游戏侧原地重命名。
// 职责：记录重命名前后绝对路径，便于后续步骤失败时按逆序恢复原路径大小写。
// 使用：confirmBlueprintMigrationWithoutOperation 在 Windows 仅大小写重命名分支维护回滚栈。
// 边界：只记录游戏侧蓝图根目录内实际完成的重命名步骤，不持久化。
type RenameStep struct {
	// OldPath 职责：保存重命名前的路径；使用：失败回滚目标；边界：与 NewPath 仅大小写不同。
	OldPath string
	// NewPath 职责：保存重命名后的路径；使用：失败回滚源路径；边界：必须位于当前 BlueprintRoot 内。
	NewPath string
}

// RenamedBlueprintPath 计算重命名后的客户端镜像绝对路径。
// 职责：根据旧路径和用户输入名称推导同目录下的新路径。
// 使用：确认迁移的回滚路径记录。
// 边界：此处只预测回滚路径，校验或读取失败时保留旧路径，实际写入仍须重新校验。
func RenamedBlueprintPath(oldPath string, targetName string) (string, bool) {
	safeName, err := WindowsName(targetName)
	if err != nil {
		return oldPath, false
	}
	info, statErr := os.Stat(oldPath)
	if statErr != nil {
		return oldPath, false
	}
	newName := safeName
	if !info.IsDir() {
		extension := filepath.Ext(oldPath)
		newName += extension
	}
	newPath := filepath.Join(filepath.Dir(oldPath), newName)
	return newPath, filepath.Clean(oldPath) != filepath.Clean(newPath)
}

// SameTarget 判断两个蓝图路径在当前操作系统下是否指向同一文件系统位置。
// 职责：在 Windows 大小写不敏感文件系统上识别仅大小写变化的原地重命名，避免误判目标冲突或误删源文件。
// 使用：PreviewBlueprintMigration、confirmBlueprintMigrationWithoutOperation 与 renameBlueprintLibraryNode 调用。
// 边界：Windows 使用 EqualFold 比较清理后的路径，其它平台保持大小写敏感比较。
func SameTarget(left string, right string) bool {
	cleanLeft := filepath.Clean(left)
	cleanRight := filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(cleanLeft, cleanRight)
	}
	return cleanLeft == cleanRight
}

// Rename 执行兼容 Windows 仅大小写变更的文件或目录重命名。
// 职责：普通重命名直接调用 os.Rename；Windows 下源与目标仅大小写不同时，通过同级临时名两步重命名以兼容目录与各类文件系统。
// 使用：renameBlueprintLibraryNode、RenameBlueprintSegments 以及蓝图迁移失败回滚调用。
// 边界：两步重命名第二步失败时会尝试恢复原名，不删除用户文件；不校验目标是否存在冲突，冲突校验由调用方负责。
func Rename(oldPath string, newPath string) error {
	cleanOld := filepath.Clean(oldPath)
	cleanNew := filepath.Clean(newPath)
	if cleanOld == cleanNew {
		return nil
	}
	if SameTarget(cleanOld, cleanNew) {
		tempPath := filepath.Join(filepath.Dir(cleanOld), fmt.Sprintf("%s.dsbox-rename-%d", filepath.Base(cleanOld), time.Now().UnixNano()))
		if err := os.Rename(cleanOld, tempPath); err != nil {
			return err
		}
		if err := os.Rename(tempPath, cleanNew); err != nil {
			_ = os.Rename(tempPath, cleanOld)
			return err
		}
		return nil
	}
	return os.Rename(cleanOld, cleanNew)
}

// RenameBlueprintSegments 在 Windows 仅大小写变化场景下逐级原地重命名游戏侧蓝图路径片段。
// 职责：同时支持单个蓝图文件名大小写调整以及父文件夹改大小写，并返回本次执行的回滚记录切片。
// 使用：confirmBlueprintMigrationWithoutOperation 在 SameTarget 命中时调用。
// 边界：仅操作 blueprintRoot 内部路径，利用 renamedSegments 去重共享父目录重命名；中途失败会先回滚本次已完成的片段重命名。
func RenameBlueprintSegments(blueprintRoot string, oldRelativePath string, newRelativePath string, renamedSegments map[string]struct{}) ([]RenameStep, error) {
	oldParts := strings.Split(filepath.ToSlash(filepath.Clean(oldRelativePath)), "/")
	newParts := strings.Split(filepath.ToSlash(filepath.Clean(newRelativePath)), "/")
	if len(oldParts) != len(newParts) {
		return nil, fmt.Errorf("蓝图仅大小写重命名路径层级不一致: %s -> %s", oldRelativePath, newRelativePath)
	}
	rollbacks := make([]RenameStep, 0, len(oldParts))
	for index := 0; index < len(oldParts); index++ {
		if oldParts[index] == newParts[index] {
			continue
		}
		segmentKey := strings.ToLower(strings.Join(newParts[:index+1], "/"))
		if _, alreadyRenamed := renamedSegments[segmentKey]; alreadyRenamed {
			continue
		}
		parentDir := blueprintRoot
		if index > 0 {
			parentDir = filepath.Join(blueprintRoot, filepath.Join(newParts[:index]...))
		}
		fromPath := filepath.Join(parentDir, oldParts[index])
		toPath := filepath.Join(parentDir, newParts[index])
		if !fileops.IsSubPath(blueprintRoot, fromPath) || !fileops.IsSubPath(blueprintRoot, toPath) {
			UndoRenames(rollbacks)
			return nil, fmt.Errorf("蓝图重命名路径越界: %s", toPath)
		}
		if err := Rename(fromPath, toPath); err != nil {
			UndoRenames(rollbacks)
			return nil, err
		}
		renamedSegments[segmentKey] = struct{}{}
		rollbacks = append(rollbacks, RenameStep{OldPath: fromPath, NewPath: toPath})
	}
	return rollbacks, nil
}

// UndoRenames 职责：逆序还原已完成的改名；使用：单条路径中途失败或整批迁移回滚。
// 边界：保持尽力回滚的行为，个别还原失败仍继续尝试更早步骤，不覆盖调用方的原始错误。
func UndoRenames(steps []RenameStep) {
	for i := len(steps) - 1; i >= 0; i-- {
		_ = Rename(steps[i].NewPath, steps[i].OldPath)
	}
}
