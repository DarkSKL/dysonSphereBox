package environment

// 文件职责：编排存档查询、导入、导出、改名、归档与索引。
// 使用：环境页选择存档后按文件组执行操作。
// 边界：保留真实根目录确认和同名附属文件的处理规则。

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	environmentModel "DysonSphereBox/model/environment"

	"gorm.io/gorm"
)

// ListSaves 返回真实存档目录列表。
// 职责：扫描 SaveRoot 并返回当前存档文件摘要。
// 使用：环境页存档标签初始化、搜索和刷新时调用。
// 边界：目录未定位时返回空列表；不会复制、删除或重命名存档。
// @MCP:tool
// @MCP:name list_saves
// @MCP:group system
// @MCP:description 查询本机存档列表
// @MCP:displayName 查询存档列表
// @MCP:prompt 适用场景：当用户需要「查询存档列表」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolListSaves
// @MCP:param query {"default":"","maxLength":100,"type":"string"}
func (service *EnvironmentManagerService) ListSaves(query string) ([]EnvironmentSaveItem, error) {
	resolver := environmentHelper.Resolver{}
	saveRoot := resolver.ResolveSaveRoot()
	if saveRoot.Path == "" || !saveRoot.Exists {
		return []EnvironmentSaveItem{}, nil
	}
	return service.listSavesAtRoot(saveRoot.Path, query)
}

// listSavesAtRoot 使用环境列表或已授权解析会话指定的目录，避免重新定位后扫描另一份存档。
func (service *EnvironmentManagerService) listSavesAtRoot(root, query string) ([]EnvironmentSaveItem, error) {
	resources, err := environmentHelper.ScanSaves(root)
	if err != nil {
		return nil, err
	}

	query = strings.ToLower(strings.TrimSpace(query))
	items := make([]EnvironmentSaveItem, 0, len(resources))
	for _, resource := range resources {
		if query != "" && !strings.Contains(strings.ToLower(resource.Name), query) {
			continue
		}
		items = append(items, EnvironmentSaveItem(resource))
	}
	return items, nil
}

// RefreshSaves 重新扫描真实存档目录。
// 职责：重新扫描存档，并在数据库可用时更新存档索引。
// 使用：存档标签点击刷新或存档操作完成后调用。
// 边界：扫描或索引写入失败时返回错误，数据库未初始化时仅返回扫描结果。
func (service *EnvironmentManagerService) RefreshSaves() ([]EnvironmentSaveItem, error) {
	items, err := service.ListSaves("")
	if err != nil {
		return nil, err
	}
	if err := service.indexSaves(items); err != nil {
		return nil, err
	}
	return items, nil
}

// RenameSave 重命名真实存档文件。
// 职责：创建环境操作记录，并成组重命名 SaveRoot 中的 .dsv 和同名 .server 文件。
// 使用：存档卡片重命名时调用。
// 边界：不会跨目录移动，不覆盖同名文件，完成后重新扫描真实 SaveRoot。
func (service *EnvironmentManagerService) RenameSave(saveId string, name string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("rename", "save", saveId, map[string]interface{}{
		"saveId": saveId,
		"name":   name,
	}, func() (EnvironmentOperationResult, error) {
		return service.renameSaveWithoutOperation(saveId, name)
	})
}

// renameSaveWithoutOperation 执行存档重命名的真实文件操作。
// 职责：定位当前存档、校验新名称并重命名真实文件。
// 使用：RenameSave 登记操作后调用。
// 边界：不创建 operation 记录，不跨目录移动。
func (service *EnvironmentManagerService) renameSaveWithoutOperation(saveId string, name string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	saveRoot := resolver.ResolveSaveRoot()
	if saveRoot.Path == "" || !saveRoot.Exists {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到存档目录")
	}
	selected, err := service.findSaveResource(saveRoot.Path, saveId)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	safeName, err := envpath.WindowsName(name)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	oldPath := filepath.Join(saveRoot.Path, filepath.FromSlash(selected.RelativePath))
	newPath := filepath.Join(filepath.Dir(oldPath), safeName+filepath.Ext(selected.FileName))
	if strings.EqualFold(oldPath, newPath) {
		items, _ := service.ListSaves("")
		return EnvironmentOperationResult{Message: "存档名称未变化", Saves: items}, nil
	}
	if envpath.Occupied(newPath) {
		return EnvironmentOperationResult{}, fmt.Errorf("同名存档已存在")
	}
	if err := environmentHelper.MoveSaveBundleSafely(oldPath, newPath); err != nil {
		return EnvironmentOperationResult{}, fmt.Errorf("重命名存档失败: %w", err)
	}
	items, err := service.RefreshSaves()
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "存档已重命名", Saves: items}, nil
}

// ImportSaves 导入存档文件到真实 SaveRoot。
// 职责：创建环境操作记录，并把用户选择的 .dsv 和同名 .server 文件复制到游戏存档目录。
// 使用：环境页存档导入操作调用。
// 边界：同名且内容不同会返回冲突；整批失败时回滚本次新建文件，不覆盖已有存档。
func (service *EnvironmentManagerService) ImportSaves(paths []string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("import", "save", "", map[string]interface{}{
		"paths": paths,
	}, func() (EnvironmentOperationResult, error) {
		return service.importSavesWithoutOperation(paths)
	})
}

// importSavesWithoutOperation 执行存档导入的真实复制逻辑。
// 职责：将文件复制到当前 SaveRoot，刷新索引后报告新增、复用和补齐的数量。
// 使用：ImportSaves 登记操作后调用。
// 边界：索引失败时只撤回本批新增文件；无法安全撤回时提示重扫。
func (service *EnvironmentManagerService) importSavesWithoutOperation(paths []string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	saveRoot := resolver.ResolveSaveRoot()
	if saveRoot.Path == "" || !saveRoot.Exists {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到存档目录")
	}
	if len(paths) == 0 {
		return EnvironmentOperationResult{}, fmt.Errorf("没有可导入的存档文件")
	}
	var items []EnvironmentSaveItem
	counts, err := environmentHelper.CopySaveBundlesWithFinalize(paths, saveRoot.Path, func() error {
		refreshed, err := service.RefreshSaves()
		items = refreshed
		return err
	})
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	message := fmt.Sprintf("新增 %d 个存档，复用 %d 个已有存档，随新存档复制 %d 个联机附档，补齐 %d 个联机附档",
		counts.Added, counts.Reused, counts.AddedCompanions, counts.CompletedCompanions)
	return EnvironmentOperationResult{Message: message, Saves: items}, nil
}

// ExportSave 导出真实存档文件到指定目录。
// 职责：创建环境操作记录，按 saveId 定位 .dsv 并连同同名 .server 复制到用户指定目录。
// 使用：环境页存档导出操作调用。
// 边界：导出失败不修改源存档；目标同名且内容不同返回冲突。
func (service *EnvironmentManagerService) ExportSave(saveId string, targetDir string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("export", "save", saveId, map[string]interface{}{
		"saveId":    saveId,
		"targetDir": targetDir,
	}, func() (EnvironmentOperationResult, error) {
		return service.exportSaveWithoutOperation(saveId, targetDir)
	})
}

// exportSaveWithoutOperation 执行存档导出的真实复制逻辑。
// 职责：定位当前真实存档并复制到用户指定目录。
// 使用：ExportSave 登记操作后调用。
// 边界：不创建 operation 记录，不修改源存档。
func (service *EnvironmentManagerService) exportSaveWithoutOperation(saveId string, targetDir string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	saveRoot := resolver.ResolveSaveRoot()
	if saveRoot.Path == "" || !saveRoot.Exists {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到存档目录")
	}
	selected, err := service.findSaveResource(saveRoot.Path, saveId)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	sourcePath := filepath.Join(saveRoot.Path, filepath.FromSlash(selected.RelativePath))
	if err := environmentHelper.CopySaveBundleSafely(sourcePath, targetDir); err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "存档已导出"}, nil
}

// DeleteSave 删除真实存档文件到应用快照目录。
// 职责：创建环境操作记录，把 .dsv 和同名 .server 一起移动到 appData/environment/snapshots/save 下。
// 使用：环境页存档删除操作在用户明确确认后调用。
// 边界：不永久删除；快照冲突或文件不可移动时返回错误并保留原文件。
func (service *EnvironmentManagerService) DeleteSave(saveId string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("delete", "save", saveId, map[string]interface{}{
		"saveId": saveId,
	}, func() (EnvironmentOperationResult, error) {
		return service.deleteSaveWithoutOperation(saveId)
	})
}

// deleteSaveWithoutOperation 执行存档快照删除的真实文件操作。
// 职责：把真实存档移动到应用快照目录并刷新列表。
// 使用：DeleteSave 登记操作后调用。
// 边界：不创建 operation 记录，不永久删除。
func (service *EnvironmentManagerService) deleteSaveWithoutOperation(saveId string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	saveRoot := resolver.ResolveSaveRoot()
	if saveRoot.Path == "" || !saveRoot.Exists {
		return EnvironmentOperationResult{}, fmt.Errorf("未找到存档目录")
	}
	selected, err := service.findSaveResource(saveRoot.Path, saveId)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	snapshotRoot, err := resolver.LibraryRoot("environment", "snapshots", "save", fmt.Sprintf("%d", time.Now().UnixNano()))
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	sourcePath := filepath.Join(saveRoot.Path, filepath.FromSlash(selected.RelativePath))
	if err := environmentHelper.MoveSaveBundleSafely(sourcePath, filepath.Join(snapshotRoot, filepath.FromSlash(selected.RelativePath))); err != nil {
		return EnvironmentOperationResult{}, err
	}
	items, err := service.RefreshSaves()
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "存档已移入应用快照", Saves: items}, nil
}

// indexSaves 写入存档最近扫描索引。
// 职责：把真实存档扫描结果保存到 environment_save_index 作为最近缓存。
// 使用：RefreshSaves 和 RunInitialSync 调用。
// 边界：索引不是存档权威；操作前仍需实时扫描。
func (service *EnvironmentManagerService) indexSaves(items []EnvironmentSaveItem) error {
	if core.GLOBAL.DB == nil {
		return nil
	}
	resolver := environmentHelper.Resolver{}
	return service.indexSavesInRoot(items, resolver.ResolveSaveRoot().Path, nil)
}

// indexSavesInRoot 职责：将存档索引写入指定根并择机提交市场记录；使用：全量扫描或单次市场导入；边界：根在事务外确定，发布回调不读库。
func (service *EnvironmentManagerService) indexSavesInRoot(items []EnvironmentSaveItem, root string, publish func() error) error {
	now := time.Now()
	records := make([]environmentModel.EnvSaveIndex, 0, len(items))
	for _, item := range items {
		records = append(records, environmentModel.EnvSaveIndex{
			ID:             item.ID,
			Name:           item.Name,
			FilePath:       filepath.Join(root, filepath.FromSlash(item.RelativePath)),
			RelativePath:   item.RelativePath,
			FileSize:       item.SizeBytes,
			LastModifiedAt: item.LastModifiedAt,
			LastSeenAt:     now,
			Status:         item.Status,
		})
	}
	return service.writeEnvironmentIndex(core.GLOBAL.DB, func(tx *gorm.DB) error {
		for _, record := range records {
			if err := tx.Save(&record).Error; err != nil {
				return err
			}
		}
		return nil
	}, publish)
}

// findSaveResource 在当前扫描列表中定位存档。
// 职责：每次存档写操作前重新扫描 SaveRoot 并查找 saveId。
// 使用：ExportSave 和 DeleteSave 调用。
// 边界：不使用旧索引作为权威，找不到时返回错误。
func (service *EnvironmentManagerService) findSaveResource(saveRoot string, saveId string) (environmentHelper.SaveResource, error) {
	saves, err := environmentHelper.ScanSaves(saveRoot)
	if err != nil {
		return environmentHelper.SaveResource{}, err
	}
	for _, save := range saves {
		if save.ID == saveId {
			return save, nil
		}
	}
	return environmentHelper.SaveResource{}, fmt.Errorf("未找到存档文件")
}
