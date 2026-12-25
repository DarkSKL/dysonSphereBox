package registry

// 文件职责：按引用差异和确认写入的目标计算安装文件登记变化。
// 使用：安装和卸载共用文件回收、共享保留和承载包迁移规则。
// 边界：只处理数据库证据，调用方核验根目录、摘要和磁盘对象。

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/model/modDependence/installed"
)

// fileDelta 职责：提供受影响文件的物理共享判断；使用：装卸计划；边界：区别数据库登记删除与实际文件删除。
type fileDelta struct {
	// removed 保存不再归属原组件的文件记录。
	removed []installed.ModInstalledFile
	// retainedPaths 保存仍有登记或即将写入的目标路径键。
	retainedPaths map[string]bool
}

// changeFiles 职责：更新受影响的文件登记并保护仍有其他归属的目标；使用：装卸计划；边界：确认覆盖不释放原组件仍有效的引用。
// 逻辑流：1. 按路径处理写入和覆盖 => 2. 按组件引用处理退役或承载包转移 => 3. 插入剩余新文件。
func (g *inventory) changeFiles(c *changes, delta graphDelta, removedRoots map[string]bool, refreshed map[string]map[string]bool, tracked map[string]domain.File, now time.Time) (fileDelta, error) {
	result := fileDelta{retainedPaths: make(map[string]bool)}
	written := make(map[string]bool, len(tracked))
	for _, row := range g.files {
		path := paths.NormalizeForCompare(row.TargetPath)
		component := fileComponent(row)
		owners := delta.owners[component]
		if incoming, overwrite := tracked[path]; overwrite {
			if incoming.ComponentKey != component && len(owners) != 0 {
				return fileDelta{}, fmt.Errorf("目标文件仍由已安装包 %s 引用，请先卸载其原组件 %s 的引用包：%s", owners[0], component, row.TargetPath)
			}
			if !written[path] && row.PackageKey == incoming.PackageKey && row.ComponentKey == incoming.ComponentKey {
				replacement := fileRecord(incoming, now)
				replacement.ID, replacement.CreatedAt = row.ID, row.CreatedAt
				c.files = append(c.files, replacement)
				written[path] = true
			} else {
				c.removeFiles = append(c.removeFiles, row.ID)
			}
			result.retainedPaths[path] = true
			continue
		}
		plannedPaths, refresh := refreshed[component]
		switch {
		case (delta.affected[component] && len(owners) == 0) || (refresh && !plannedPaths[path]):
			c.removeFiles = append(c.removeFiles, row.ID)
			result.removed = append(result.removed, row)
			continue
		case removedRoots[row.PackageKey] || (delta.affected[component] && !slices.Contains(owners, row.PackageKey)):
			if len(owners) == 0 {
				c.removeFiles = append(c.removeFiles, row.ID)
				result.removed = append(result.removed, row)
				continue
			}
			// 历史空组件键以原承载包为身份，移交时必须把它写成显式组件键。
			row.ComponentKey = component
			row.PackageKey = owners[0]
			c.files = append(c.files, row)
		}
		result.retainedPaths[path] = true
	}
	for _, path := range slices.Sorted(maps.Keys(tracked)) {
		if !written[path] {
			c.files = append(c.files, fileRecord(tracked[path], now))
		}
		result.retainedPaths[path] = true
	}
	return result, nil
}

// retiredFiles 职责：按物理目标去重并排除保留路径；使用：安装退役计划；边界：同路径历史校验证据相互矛盾时中止。
func (f fileDelta) retiredFiles() ([]installed.ModInstalledFile, error) {
	rows := make(map[string]installed.ModInstalledFile)
	for _, row := range f.removed {
		key := paths.NormalizeForCompare(row.TargetPath)
		if f.retainedPaths[key] {
			continue
		}
		if previous, exists := rows[key]; exists {
			if !strings.EqualFold(previous.Sha256, row.Sha256) {
				return nil, fmt.Errorf("旧模组文件登记摘要不一致：%s", row.TargetPath)
			}
			continue
		}
		rows[key] = row
	}
	result := make([]installed.ModInstalledFile, 0, len(rows))
	for _, key := range slices.Sorted(maps.Keys(rows)) {
		result = append(result, rows[key])
	}
	return result, nil
}

// fileRecord 职责：将上层确认登记的文件转换为已安装模型；使用：文件差异；边界：不尝试接管现有外部文件。
func fileRecord(file domain.File, now time.Time) installed.ModInstalledFile {
	return installed.ModInstalledFile{
		PackageKey: file.PackageKey, ComponentKey: file.ComponentKey,
		SourcePath: file.SourcePath, TargetPath: file.TargetPath, RelativePath: file.RelativePath,
		Sha256: file.Sha256, FileSize: file.FileSize, CreatedAt: now,
	}
}
