package environment

// 文件职责：维护机甲镜像和球壳库写入、冲突保护与可恢复删除。
// 使用：环境服务验证目录权限后调用，市场复用环境服务。
// 边界：不隐式写入推断路径，不覆盖同名异内容文件，不删除整个目录。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// assetWrites 职责：串行化跨服务实例的机甲与球壳写入；使用：导入、同步和删除；边界：只在本地文件操作期间持有。
var assetWrites sync.Mutex

// ImportManagedFiles 职责：批量写入机甲或球壳；使用：文件选择和市场导入；边界：仅机甲需要确认的游戏根，球壳只写应用库。
// 逻辑流：验证全部来源 => 检查根目录 => 逐一复核冲突 => 复用存档批量复制及失败回滚。
func ImportManagedFiles(kind string, paths []string, mechaRoot RootResolution) error {
	if len(paths) == 0 {
		return fmt.Errorf("请先选择文件")
	}
	if kind != "shell" && kind != "mecha" {
		return fmt.Errorf("不支持的资源类型")
	}
	library, err := (Resolver{}).LibraryRoot(kind + "s")
	if err != nil {
		return err
	}
	roots := []string{library}
	if kind == "mecha" {
		if mechaRoot.NeedConfirm || !filepath.IsAbs(mechaRoot.Path) {
			return fmt.Errorf("请先确认机甲目录")
		}
		if !strings.EqualFold(library, mechaRoot.Path) {
			roots = append(roots, mechaRoot.Path)
		}
	}
	assetWrites.Lock()
	defer assetWrites.Unlock()
	for _, path := range paths {
		if kind == "shell" {
			if _, err := ReadShellFile(path); err != nil {
				return err
			}
		} else if err := checkAssetFile(path, ".mecha"); err != nil {
			return err
		}
	}
	for _, root := range roots {
		if err := checkLibraryRoot(root); err != nil {
			return err
		}
	}
	return copyResourceBatch(paths, roots...)
}

// checkLibraryRoot 职责：拒绝根目录链接或文件占位；使用：创建本地库和确认后的机甲目录；边界：不存在时由复制流程创建。
func checkLibraryRoot(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("资源目标不是普通目录：%s", path)
	}
	return nil
}

// WriteShellCode 职责：净化文件名并保存 UTF-8 球壳编码；使用：快速导入；边界：路径分隔符与设备名拒绝，不能覆盖同名异内容。
func WriteShellCode(name, code string) error {
	name = strings.TrimSpace(name)
	if strings.EqualFold(filepath.Ext(name), ".txt") {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	if strings.ContainsAny(name, "/\\") || filepath.VolumeName(name) != "" {
		return fmt.Errorf("球壳名称不能包含路径")
	}
	name = strings.Trim(strings.Map(func(c rune) rune {
		if c < 32 || strings.ContainsRune(`<>:"|?*`, c) {
			return '_'
		}
		return c
	}, name), ". ")
	if name == "" || !filepath.IsLocal(name+".txt") || isCommonTemporaryEnvironmentDir(name) {
		return fmt.Errorf("球壳名称无效")
	}
	code, err := NormalizeShellCode(code)
	if err != nil {
		return err
	}
	library, err := (Resolver{}).LibraryRoot("shells")
	if err != nil {
		return err
	}
	assetWrites.Lock()
	defer assetWrites.Unlock()
	if err := checkLibraryRoot(library); err != nil {
		return err
	}
	target := filepath.Join(library, name+".txt")
	if info, err := os.Lstat(target); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("目标不是普通文件")
	}
	if _, err := os.Lstat(target + ".dsbox.tmp"); !os.IsNotExist(err) {
		return fmt.Errorf("目标临时文件被占用，请稍后重试")
	}
	_, err = WriteTextFileIntoRootSafely(library, name+".txt", code, false)
	return err
}

// ArchiveManagedAsset 职责：按实时扫描的编号将文件移入应用快照；使用：机甲与球壳删除；边界：镜像内容已变化时不删除，跨盘失败尝试恢复。
// 逻辑流：重新扫描 => 校验文件和快照路径 => 移动原文件 => 仅删除内容完全匹配的冗余镜像。
func ArchiveManagedAsset(kind, id string) error {
	assetWrites.Lock()
	defer assetWrites.Unlock()
	item, err := findManagedAsset(kind, id)
	if err != nil {
		return err
	}
	if err := checkAssetFile(item.path, filepath.Ext(item.FileName)); err != nil {
		return err
	}
	root, err := (Resolver{}).LibraryRoot("environment", "snapshots", kind, fmt.Sprint(time.Now().UnixNano()))
	if err != nil {
		return err
	}
	snapshot, err := MoveFileToSnapshotSafely(item.path, root, item.RelativePath)
	if err != nil || item.mirror == "" {
		return err
	}
	hash, _, err := HashFile(snapshot)
	if err == nil {
		err = RemoveFileIfHashMatches(item.mirror, hash)
	}
	if err != nil {
		_, restoreErr := MoveFileToSnapshotSafely(snapshot, filepath.Dir(item.path), item.FileName)
		return errors.Join(err, restoreErr)
	}
	return nil
}
