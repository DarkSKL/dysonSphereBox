package repair

// 文件职责：处理历史裸露文件占用了组件目录名称的情况。
// 使用：单个源文件即为目标父目录时；边界：只撤销本次创建的专用目录，遇到占用保留恢复用暂存文件。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/fileops"
	legacyPlan "DysonSphereBox/helper/modDependence/installer/migration/legacy/plan"
	"DysonSphereBox/helper/modDependence/modownership"
)

// repairScopedFileWithBlockingDirectory 职责：暂移旧名称、创建组件目录并安装原文件；使用：已核实稳定归属；边界：失败时只恢复自己持有的对象。
func repairScopedFileWithBlockingDirectory(root string, item legacyPlan.ScopedFileRepairPlan, id, digest string) (func() error, error) {
	temp := scopedRepairTempPath(item.CurrentPath)
	if err := moveNew(root, item.CurrentPath, temp, id, digest); err != nil {
		return nil, err
	}
	restoreTemp := func() error { return moveNew(root, temp, item.CurrentPath, id, digest) }
	if err := os.Mkdir(item.CurrentPath, 0755); err != nil {
		return nil, errors.Join(err, restoreTemp())
	}

	directoryID, err := fileops.FileIdentity(item.CurrentPath)
	if err != nil {
		return nil, err
	}
	removeDir := func() error {
		actual, err := fileops.FileIdentity(item.CurrentPath)
		if err != nil || actual != directoryID {
			return fmt.Errorf("历史迁移目录已变化：%s", item.CurrentPath)
		}
		return os.Remove(item.CurrentPath)
	}
	record := item.Record
	record.TargetPath, record.RelativePath = item.NextPath, item.NextRelativePath
	if _, err := modownership.MarketRelative(root, record); err != nil {
		return nil, errors.Join(err, removeDir(), restoreTemp())
	}
	if err := moveNew(root, temp, item.NextPath, id, digest); err != nil {
		return nil, errors.Join(err, removeDir(), restoreTemp())
	}
	return func() error {
		if err := moveNew(root, item.NextPath, temp, id, digest); err != nil {
			return err
		}
		if err := removeDir(); err != nil {
			return errors.Join(err, moveNew(root, temp, filepath.Join(item.CurrentPath, filepath.Base(item.NextPath)), id, digest))
		}
		return restoreTemp()
	}, nil
}
