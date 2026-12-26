package environment

// 文件职责：管理本机模组导入和首次同步。
// 使用：客户端本机模组资源。
// 边界：客户端镜像与游戏归属分开提交。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DysonSphereBox/core"
	environmentHelper "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	environmentModel "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// ImportMod 职责：在模组写入锁内批量导入目录、ZIP 或裸 DLL 到客户端资源库。
// 使用：本机、论坛、市场共用；边界：校验完整包，不混合已有目录，不写游戏目录。
func (service *EnvironmentManagerService) ImportMod(paths []string) (EnvironmentOperationResult, error) {
	return service.runRecordedLocalResourceOperation("import", "mod", "", map[string]interface{}{
		"paths": paths,
	}, func() (EnvironmentOperationResult, error) {
		release, err := service.acquireModWrite()
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		defer release()
		return service.importModWithoutOperation(paths)
	})
}

// importModWithoutOperation 职责：先准备全部来源，再按整包提交本批资源和索引。
// 使用：ImportMod 持锁后调用；边界：不替换旧包，列表或索引失败时撤回本次新增目录。
// 逻辑流：逐项校验与解压 => 整批预检和暂存 => 发布目录 => 校验列表并事务写入本批索引。
func (service *EnvironmentManagerService) importModWithoutOperation(paths []string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	libraryRoot, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	tempParent, err := resolver.LibraryRoot("environment", "import-tmp")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	if err := fileops.EnsureSafeDirectory(filepath.Dir(libraryRoot), tempParent); err != nil {
		return EnvironmentOperationResult{}, err
	}
	importTmpRoot, err := os.MkdirTemp(tempParent, "mod-")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	// 每个解压或暂存目录自行回收；若重试期间有外部对象占位，外层只移除已空的工作目录。
	defer os.Remove(importTmpRoot)

	sources := make([]environmentHelper.ModImportSource, 0, len(paths))
	for _, sourcePath := range paths {
		sourcePath = strings.TrimSpace(sourcePath)
		if sourcePath == "" {
			continue
		}
		importSource, targetName, cleanup, err := service.prepareModImportSource(sourcePath, importTmpRoot)
		if cleanup != nil {
			defer cleanup()
		}
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		id := environmentHelper.ModLibraryItemID(targetName)
		if err := service.checkPendingModDelete(id); err != nil {
			return EnvironmentOperationResult{}, err
		}
		target := filepath.Join(libraryRoot, targetName)
		if err := service.checkModLibraryRecovery(id, target); err != nil {
			return EnvironmentOperationResult{}, err
		}
		if _, err := os.Lstat(target); os.IsNotExist(err) {
			available, err := service.modLibraryNameAvailable(targetName)
			if err != nil {
				return EnvironmentOperationResult{}, err
			}
			if !available {
				return EnvironmentOperationResult{}, fmt.Errorf("同名模组 %s 的原库副本已丢失，但仍有同步或恢复记录。请恢复原副本，或使用不同的目录名导入", targetName)
			}
		} else if err != nil {
			return EnvironmentOperationResult{}, err
		}
		sources = append(sources, environmentHelper.ModImportSource{Directory: importSource, Name: targetName})
	}
	if len(sources) == 0 {
		return EnvironmentOperationResult{}, fmt.Errorf("没有可导入的 Mod 资源")
	}
	var result EnvironmentOperationResult
	err = environmentHelper.ImportModDirectories(sources, libraryRoot, importTmpRoot, func(imported []environmentHelper.ImportedModDirectory) error {
		items, err := service.ListMods("")
		if err != nil {
			return err
		}
		if err := service.upsertScannedModItems(items, imported); err != nil {
			return err
		}
		added := 0
		for _, dir := range imported {
			if dir.Created {
				added++
			}
		}
		result = EnvironmentOperationResult{Message: fmt.Sprintf("新增 %d 个 Mod，复用 %d 个已有 Mod", added, len(imported)-added), Mods: items}
		return nil
	})
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return result, nil
}

// prepareModImportSource 准备 Mod 导入源目录。
// 职责：识别目录、裸 DLL 与 ZIP 包，并返回可复制的目录和资源库目录名。
// 使用：ImportMod 遍历用户路径时调用。
// 边界：清理函数由调用方执行，任何布局校验失败都不创建资源库项目。
// 逻辑流：1. 识别来源 => 2. 目录直接体检、裸 DLL 暂存、ZIP 独立解压后统一准备 => 3. 交回来源与清理函数。
func (service *EnvironmentManagerService) prepareModImportSource(sourcePath string, importTmpRoot string) (string, string, func(), error) {
	sourcePath = strings.TrimSpace(sourcePath)
	info, err := os.Lstat(sourcePath)
	if err != nil {
		return "", "", nil, fmt.Errorf("读取导入路径失败: %w", err)
	}
	if info.IsDir() {
		if _, err := environmentHelper.InspectModSource(sourcePath); err != nil {
			return "", "", nil, err
		}
		return sourcePath, filepath.Base(sourcePath), nil, nil
	}
	if !info.Mode().IsRegular() {
		return "", "", nil, fmt.Errorf("模组来源不是普通文件或目录: %s", sourcePath)
	}
	ext := strings.ToLower(filepath.Ext(sourcePath))
	if ext == ".dll" {
		if _, err := environmentHelper.InspectModSource(sourcePath); err != nil {
			return "", "", nil, err
		}
		stem := strings.TrimSuffix(filepath.Base(sourcePath), filepath.Ext(sourcePath))
		if strings.HasSuffix(strings.ToLower(stem), ".mm") {
			stem = stem[:len(stem)-len(".mm")]
		}
		// 同名 DLL 或普通插件和补丁只能按整包比较，不共用临时目录。
		root, err := os.MkdirTemp(importTmpRoot, "dll-")
		if err != nil {
			return "", "", nil, err
		}
		cleanup := func() { _ = os.RemoveAll(root) }
		target := filepath.Join(root, filepath.Base(sourcePath))
		if _, err := environmentHelper.CopyFileSafely(sourcePath, target, filepath.Base(sourcePath)); err != nil {
			return "", "", cleanup, err
		}
		return root, stem, cleanup, nil
	}
	if ext != ".zip" {
		return "", "", nil, fmt.Errorf("不支持的 Mod 导入类型: %s", sourcePath)
	}
	if err := os.MkdirAll(importTmpRoot, 0755); err != nil {
		return "", "", nil, fmt.Errorf("创建导入临时目录失败: %w", err)
	}
	extractRoot, err := os.MkdirTemp(importTmpRoot, "extract-")
	if err != nil {
		return "", "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(extractRoot) }
	if err := environmentHelper.ExtractZipToDirectorySafely(sourcePath, extractRoot); err != nil {
		return "", "", cleanup, err
	}
	modRoot, targetName, _, err := environmentHelper.PrepareModImportDir(extractRoot, sourcePath)
	return modRoot, targetName, cleanup, err
}

// newModSyncSources 职责：综合安装器归属、启用状态、现有文件证据和库目录筛选可纳管项。
// 使用：预览和实际同步共用；边界：即使镜像缺失，也不能用 plugins 覆盖已启用包的多目录清单。
func (service *EnvironmentManagerService) newModSyncSources(gameRoot, libraryRoot string) ([]environmentHelper.ModImportSource, error) {
	managedDirs, err := service.installerManagedModDirs(gameRoot)
	if err != nil {
		return nil, err
	}
	tracked := make(map[string]bool)
	if db := core.GLOBAL.DB; db != nil {
		var registered, removing []string
		if err := db.Model(&environmentModel.EnvItem{}).Where("kind = ?", "mod").Pluck("id", &registered).Error; err != nil {
			return nil, err
		}
		if err := service.pendingModDeleteRows(db).Pluck("item_id", &removing).Error; err != nil {
			return nil, err
		}
		for _, id := range append(registered, removing...) {
			tracked[id] = true
		}
		var synced []environmentModel.EnvSyncedFile
		if err := db.Select("item_id", "target_path").Where("kind = ?", "mod").Find(&synced).Error; err != nil {
			return nil, err
		}
		for _, file := range synced {
			tracked[file.ItemID] = true
			if name := service.modPluginDir(gameRoot, file.TargetPath); name != "" {
				managedDirs[name] = struct{}{}
			}
		}
	}
	return environmentHelper.NewModSyncSources(gameRoot, libraryRoot, managedDirs, tracked)
}

// syncExistingMods 职责：仅将游戏侧未纳管的一级模组目录镜像并登记为已启用。
// 使用：RunInitialSync 处理 mod/all；边界：已有登记保持原样，无登记的完整同内容镜像可复用，单包失败不影响其它包。
// 逻辑流：筛选新目录 => 核对目标库项的恢复记录 => 逐包发布并登记同步证据 => 登记失败时撤销该包的新增副本。
func (service *EnvironmentManagerService) syncExistingMods(resolver environmentHelper.Resolver) (int, []string) {
	modRoot := resolver.ResolveModRoot()
	if modRoot.Path == "" || !modRoot.Exists {
		return 0, []string{}
	}
	bepRoot := envpath.BepInExRoot(modRoot.Path)
	if err := service.checkModFramework(bepRoot); err != nil {
		return 0, []string{err.Error()}
	}
	if err := service.checkLegacyModRecovery(); err != nil {
		return 0, []string{err.Error()}
	}
	if actual, err := filepath.EvalSymlinks(modRoot.Path); err != nil || !paths.Equal(actual, modRoot.Path) {
		return 0, []string{"当前游戏模组目录经过链接或已变化，无法纳管"}
	}
	libraryRoot, err := resolver.LibraryRoot("plugins")
	if err != nil {
		return 0, []string{err.Error()}
	}
	db := core.GLOBAL.DB
	failures := []string{}
	if err := service.recoverModInitialSyncs(db, &EnvironmentRecoverySummary{}); err != nil {
		failures = append(failures, err.Error())
	}
	sources, err := service.newModSyncSources(modRoot.Path, libraryRoot)
	if err != nil {
		return 0, append(failures, fmt.Sprintf("检查本机模组归属失败: %v", err))
	}
	if len(sources) == 0 {
		return 0, failures
	}
	tempRoot, err := resolver.LibraryRoot("environment", "import-tmp")
	if err != nil {
		return 0, append(failures, err.Error())
	}
	if err := fileops.EnsureSafeDirectory(filepath.Dir(libraryRoot), tempRoot); err != nil {
		return 0, append(failures, err.Error())
	}
	synced := 0
	for _, source := range sources {
		// 与正式发布共用写入许可，必须在搬动目录和开启索引事务前检查同一库项。
		id := environmentHelper.ModLibraryItemID(source.Name)
		if err := service.checkPendingModDelete(id); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", source.Name, err))
			continue
		}
		if err := service.checkModLibraryRecovery(id, filepath.Join(libraryRoot, source.Name)); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", source.Name, err))
			continue
		}
		var receipt environmentModel.EnvOperation
		var evidence modInitialSyncEvidence
		committed := false
		err := environmentHelper.ImportModDirectoryWithRecovery(source, libraryRoot, tempRoot, func(publication environmentHelper.ModImportPublication) error {
			var err error
			receipt, evidence, err = service.prepareModInitialSync(db, publication)
			return err
		}, func(imported []environmentHelper.ImportedModDirectory) error {
			mods, err := environmentHelper.ScanMods(libraryRoot)
			if err != nil {
				return err
			}
			for _, mod := range mods {
				if environmentHelper.ModLibraryDirName(mod.LibraryPath) != imported[0].Name {
					continue
				}
				if !mod.Supported {
					return fmt.Errorf("无法纳管模组: %s", mod.Warning)
				}
				item := modProjection(mod).record(environmentHelper.EnvironmentStateEnabled, "detected")
				plans := environmentHelper.RetargetModPlans(imported[0].Files, filepath.Join(libraryRoot, imported[0].Name), source.Directory)
				var commitErr error
				if imported[0].Created {
					commitErr = service.commitDetectedMod(item, bepRoot, plans, func(tx *gorm.DB) error {
						if err := evidence.verifyParents(); err != nil {
							return err
						}
						if err := evidence.verifyOriginal(); err != nil {
							return err
						}
						if _, err := evidence.verifyMirror(evidence.Target, false); err != nil {
							return err
						}
						return service.changeModInitialSyncState(tx, receipt, "")
					})
				} else {
					commitErr = service.saveDetectedMod(item, bepRoot, plans)
				}
				if commitErr != nil {
					return commitErr
				}
				committed = true
				synced++
				return nil
			}
			return fmt.Errorf("未找到新增的模组目录")
		})
		if err != nil {
			if receipt.ID != 0 && !committed {
				// 重新读取已提交凭据，避免误撤回提交结果一时无法确认的镜像。
				loadErr := service.pendingModInitialSyncs(db).Take(&receipt, receipt.ID).Error
				if loadErr == nil {
					_, loadErr = service.settleModInitialSync(db, receipt)
				}
				if !errors.Is(loadErr, gorm.ErrRecordNotFound) {
					err = errors.Join(err, loadErr)
				}
			}
			if committed {
				failures = append(failures, fmt.Sprintf("%s 已纳管，暂存清理失败: %v", source.Name, err))
			} else {
				failures = append(failures, fmt.Sprintf("%s: %v", source.Name, err))
			}
		}
	}
	return synced, failures
}

// saveDetectedMod 职责：登记首次纳管的完整文件快照；使用：镜像已发布并扫描成功后；边界：再次核对游戏文件和配置根，只创建本轮的新条目。
func (service *EnvironmentManagerService) saveDetectedMod(item environmentModel.EnvItem, root string, files []environmentHelper.SyncedFilePlan) error {
	return service.commitDetectedMod(item, root, files, nil)
}

// commitDetectedMod 职责：原子登记模组、文件及发布凭据；使用：首次纳管；边界：旧库项复用没有待关闭的凭据。
func (service *EnvironmentManagerService) commitDetectedMod(item environmentModel.EnvItem, root string, files []environmentHelper.SyncedFilePlan, closeReceipt func(*gorm.DB) error) error {
	db := core.GLOBAL.DB
	inventory, err := modownership.NewPlan(db, root)
	if err != nil {
		return err
	}
	if err := inventory.GuardLocal(item.ID); err != nil {
		return err
	}
	library, err := (environmentHelper.Resolver{}).ResolveLibraryPath("mod", item.LibraryPath)
	if err != nil {
		return err
	}
	records := make([]environmentModel.EnvSyncedFile, 0, len(files))
	now := time.Now()
	for _, file := range files {
		records = append(records, environmentModel.EnvSyncedFile{
			ItemID: item.ID, Kind: "mod", SourcePath: file.SourcePath, TargetPath: file.TargetPath,
			TargetRootPath: root, RelativePath: file.RelativePath, SHA256: file.SHA256, FileSize: file.FileSize, SyncedAt: now,
		})
	}
	return inventory.Execute(context.Background(), func(tx *gorm.DB) error {
		for _, record := range records {
			// 目录筛选只用于预检，登记前仍按目标坐标复核每个文件的归属和内容。
			_, hash, err := inventory.CheckLocalFile(record)
			if err != nil {
				return err
			}
			if hash == "" {
				return fmt.Errorf("待纳管的游戏文件已消失或不属于模组载荷：%s", record.TargetPath)
			}
			if err := modownership.CheckLibraryFile(library, record.SourcePath); err != nil {
				return err
			}
			if err := modownership.CheckDigest(record.SourcePath, record.SHA256); err != nil {
				return err
			}
		}
		if err := tx.Create(&item).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(&records, 100).Error; err != nil {
			return err
		}
		if closeReceipt != nil {
			return closeReceipt(tx)
		}
		return nil
	})
}
