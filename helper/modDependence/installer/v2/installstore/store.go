package installstore

// 文件职责：保存 V2 安装器的组件及文件清单。
// 使用：远端安装流程在单个 artifact 文件复制完成后调用，用于建立组件、包组件关系和文件归属。
// 边界：同一组件和目标仅保留一份文件归属，其他包的组件引用不变，文件回滚由会话清理负责。

import (
	modDependenceResponse "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/helper/modDependence/installer/shared"
	v2Artifact "DysonSphereBox/helper/modDependence/installer/v2/artifact"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
	modDependenceModel "DysonSphereBox/model/modDependence/installed"
	"encoding/json"
	"fmt"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

// SaveArtifact 保存单个组件及其安装文件清单。
// 职责：upsert 新安装组件、维护 package-component 关系，并写入文件归属记录。
// 使用：每个 artifact 文件复制成功后或复用已安装依赖时调用。
// 边界：复用组件必须存在且不能写入新文件或覆盖元数据；数据库失败交给上层清理会话。
// 逻辑流：1. 校验复用组件或写入新组件 => 2. 确保包组件关系 => 3. 在同一事务内移交同组件目标归属并写入清单。
func SaveArtifact(pack modDependenceResponse.RemoteModPackageDTO, artifact v2Artifact.Artifact, files []installplan.File) error {
	db, err := shared.RequireDatabase()
	if err != nil {
		return err
	}

	componentRaw, _ := json.Marshal(artifact)
	component := modDependenceModel.ModInstalledComponent{
		ComponentKey:       artifact.ComponentKey,
		Source:             string(artifact.Source),
		SourceDependencyID: artifact.ComponentKey,
		Namespace:          artifact.Namespace,
		Name:               artifact.Name,
		DisplayName:        artifact.DisplayName,
		Version:            artifact.Version,
		DownloadURL:        artifact.DownloadURL,
		ArtifactKind:       string(artifact.ArtifactKind),
		LocalPath:          artifact.LocalPath,
		Raw:                datatypes.JSON(componentRaw),
		UpdatedAt:          time.Now(),
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if artifact.ReuseExisting {
			if len(files) > 0 {
				return fmt.Errorf("复用组件不能写入新的文件记录：%s", artifact.ComponentKey)
			}
			if err := tx.Where("component_key = ?", artifact.ComponentKey).Take(&modDependenceModel.ModInstalledComponent{}).Error; err != nil {
				return fmt.Errorf("复用组件不存在或无法读取：%s：%w", artifact.ComponentKey, err)
			}
		} else {
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "component_key"}}, UpdateAll: true}).Create(&component).Error; err != nil {
				return err
			}
		}

		relation := modDependenceModel.ModInstalledPackageComponent{
			PackageKey:   pack.Key,
			ComponentKey: artifact.ComponentKey,
			CreatedAt:    time.Now(),
		}
		if err := tx.Where("package_key = ? AND component_key = ?", relation.PackageKey, relation.ComponentKey).
			FirstOrCreate(&relation).Error; err != nil {
			return err
		}

		for _, file := range files {
			// 即使原文件缺失，复制前的 PreviousRecords 仍保存旧归属，后续失败时由会话按原包恢复。
			targets := installpath.ValuesForQuery(file.TargetPath)
			if err := tx.Where("component_key = ? AND lower(target_path) IN ? AND package_key <> ?", file.ComponentKey, targets, file.PackageKey).
				Delete(&modDependenceModel.ModInstalledFile{}).Error; err != nil {
				return err
			}
			record := modDependenceModel.ModInstalledFile{
				PackageKey:   file.PackageKey,
				ComponentKey: file.ComponentKey,
				SourcePath:   file.SourcePath,
				TargetPath:   file.TargetPath,
				RelativePath: file.RelativePath,
				Sha256:       file.Sha256,
				FileSize:     file.FileSize,
				CreatedAt:    time.Now(),
			}
			if err := tx.Where("package_key = ? AND lower(target_path) IN ?", file.PackageKey, targets).
				Assign(record).
				FirstOrCreate(&record).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
