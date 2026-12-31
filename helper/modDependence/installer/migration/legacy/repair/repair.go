package repair

// 文件职责：把已确认的历史裸露文件移入组件目录，并随事务更新登记。
// 使用：历史修复入口逐个执行；边界：只触碰当前游戏根内验证通过且未暂停的稳定归属。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/core"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/gamepath"
	legacyPlan "DysonSphereBox/helper/modDependence/installer/migration/legacy/plan"
	"DysonSphereBox/helper/modDependence/modownership"
	"gorm.io/gorm"
)

// RepairScopedFile 职责：校验当前根、归属、指纹和目标后移动单个文件；使用：历史修复启动阶段；边界：数据库提交失败按同一文件身份移回原位置。
func RepairScopedFile(item legacyPlan.ScopedFileRepairPlan) error {
	root, err := modownership.CurrentRoot()
	if errors.Is(err, gamepath.ErrGameDirNotConfigured) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fileops.IsSubPath(root, item.CurrentPath) {
		return nil
	}
	if paths.Equal(item.CurrentPath, item.NextPath) {
		return nil
	}
	parent := filepath.Dir(root)
	physical, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	if !paths.Equal(parent, physical) {
		return errors.New("历史模组文件的游戏根经过链接")
	}
	db := core.GLOBAL.DB
	allowed, err := availableForRepair(db, item)
	if err != nil || !allowed {
		return err
	}
	if err := modownership.CheckGameNotRunning(root); err != nil {
		return err
	}
	// 没有持久化对象身份的旧暂存不参与自动搬运。发现断点时保留现场，并让后续重试仍能看到这条记录。
	if err := checkInterruptedLayout(root, item); err != nil {
		return err
	}
	if _, err := modownership.MarketRelative(root, item.Record); err != nil {
		return err
	}
	digest, err := modownership.Digest(item.CurrentPath)
	if err != nil {
		return err
	}
	if digest == "" || !strings.EqualFold(digest, item.Record.Sha256) {
		return nil
	}
	id, err := fileops.FileIdentity(item.CurrentPath)
	if err != nil {
		return err
	}

	if err := modownership.CheckRoot(root); err != nil {
		return err
	}
	if err := modownership.CheckGameNotRunning(root); err != nil {
		return err
	}
	var undo func() error
	if paths.Equal(item.CurrentPath, filepath.Dir(item.NextPath)) {
		undo, err = repairScopedFileWithBlockingDirectory(root, item, id, digest)
	} else {
		undo, err = repairUnblockedFile(root, item, id, digest)
	}
	if err != nil || undo == nil {
		return err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		allowed, err := availableForRepair(tx, item)
		if err != nil {
			return err
		}
		if !allowed {
			return errors.New("历史模组文件归属在迁移时变化")
		}
		return updateFileRecordPath(tx, item)
	})
	if err != nil && undo != nil {
		return errors.Join(err, undo())
	}
	return err
}

// checkInterruptedLayout 职责：报告可能处于登记未提交阶段的旧布局迁移；使用：尝试移动前；边界：名称和摘要本身不足以自动移回或接管文件。
func checkInterruptedLayout(root string, item legacyPlan.ScopedFileRepairPlan) error {
	temp := scopedRepairTempPath(item.CurrentPath)
	if _, err := modownership.Relative(root, temp); err != nil {
		return err
	}
	if _, err := os.Lstat(temp); err == nil {
		return fmt.Errorf("发现历史迁移暂存 %s，请保留该文件并核对原路径 %s，恢复原件后重新进入资源页", temp, item.CurrentPath)
	} else if !os.IsNotExist(err) {
		return err
	}

	info, err := os.Lstat(item.CurrentPath)
	switch {
	case err == nil && !info.IsDir():
		return nil
	case err != nil && !os.IsNotExist(err):
		return err
	}
	if _, err := modownership.Relative(root, item.NextPath); err != nil {
		return err
	}
	if _, err := os.Lstat(item.NextPath); err == nil {
		return fmt.Errorf("旧文件登记仍指向 %s，迁移目标 %s 已有对象。请保留现有文件并核对原件位置后重新进入资源页", item.CurrentPath, item.NextPath)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// repairUnblockedFile 职责：排他迁移到普通组件目录；使用：原文件没有占用目标父目录时；边界：存在目标直接跳过，不凭相同指纹接管外部文件。
func repairUnblockedFile(root string, item legacyPlan.ScopedFileRepairPlan, id, digest string) (func() error, error) {
	if _, err := os.Lstat(item.NextPath); err == nil {
		return nil, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	record := item.Record
	record.TargetPath, record.RelativePath = item.NextPath, item.NextRelativePath
	if _, err := modownership.MarketRelative(root, record); err != nil {
		return nil, err
	}
	if err := fileops.EnsureSafeDirectory(root, filepath.Dir(item.NextPath)); err != nil {
		return nil, err
	}
	if err := moveNew(root, item.CurrentPath, item.NextPath, id, digest); err != nil {
		return nil, err
	}
	return func() error { return moveNew(root, item.NextPath, item.CurrentPath, id, digest) }, nil
}

// moveNew 职责：核验文件身份并排他建立新名称；使用：历史移动和回滚；边界：不能覆盖同名对象，拒绝链接和被替换的源。
func moveNew(root, source, target, id, digest string) error {
	if err := modownership.CheckRoot(root); err != nil {
		return err
	}
	if _, err := modownership.Relative(root, source); err != nil {
		return err
	}
	if _, err := modownership.Relative(root, target); err != nil {
		return err
	}
	actual, err := fileops.FileIdentity(source)
	if err != nil || !modownership.SamePublication(id, actual) {
		return fmt.Errorf("迁移时原文件对象发生变化：%s", source)
	}
	if err := modownership.CheckDigest(source, digest); err != nil {
		return err
	}
	return fileops.MoveNew(source, target)
}
