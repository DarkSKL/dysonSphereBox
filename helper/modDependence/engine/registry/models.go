package registry

// 文件职责：把安装结果和迁移的根入口转换为稳定的数据库登记。
// 使用：安装计划预先验证序列化结果，提交时直接使用模型。
// 边界：不填写安装进度、临时状态和恢复清单。

import (
	"encoding/json"
	"strings"
	"time"

	api "DysonSphereBox/apiDefinition/modDependence"
	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/model/modDependence/installed"
)

// packageRecord 职责：持久化稳定包元数据并保留现有安装时间；使用：安装及升级；边界：不记录执行进度。
func packageRecord(pack api.RemoteModPackageDTO, previous installed.ModInstalledPackage, now time.Time) (installed.ModInstalledPackage, error) {
	raw, err := json.Marshal(pack)
	if err != nil {
		return installed.ModInstalledPackage{}, err
	}
	tags, err := json.Marshal(pack.Tags)
	if err != nil {
		return installed.ModInstalledPackage{}, err
	}
	versions, err := json.Marshal(pack.GameVersions)
	if err != nil {
		return installed.ModInstalledPackage{}, err
	}
	installedAt := previous.InstalledAt
	if installedAt.IsZero() {
		installedAt = now
	}
	return installed.ModInstalledPackage{
		ID:         previous.ID,
		PackageKey: pack.Key, Source: string(pack.Source), SourcePackageID: pack.SourcePackageID,
		Namespace: pack.Namespace, Name: pack.Name, DisplayName: pack.DisplayName, Version: pack.Version,
		Description: pack.Description, Author: pack.Author, DownloadURL: pack.DownloadURL,
		PackageURL: pack.PackageURL, CoverURL: pack.CoverURL, ArtifactKind: string(pack.ArtifactKind), LocalPath: pack.LocalPath,
		DownloadCount: pack.DownloadCount, DependencyCount: pack.DependencyCount, PackageSize: pack.PackageSize,
		Tags: tags, GameVersions: versions, Trustworthiness: pack.Trustworthiness, Raw: raw,
		InstallState: string(installstate.StateInstalled), InstalledAt: installedAt, UpdatedAt: now,
	}, nil
}

// migratedPackage 职责：把独立安装的旧根入口迁移到作为依赖选定的新版本；使用：升级计划；边界：保留可用的历史展示元数据。
func migratedPackage(old installed.ModInstalledPackage, component domain.Component, now time.Time) (installed.ModInstalledPackage, error) {
	var pack api.RemoteModPackageDTO
	if len(old.Raw) != 0 {
		if err := json.Unmarshal(old.Raw, &pack); err != nil {
			return installed.ModInstalledPackage{}, err
		}
	}
	pack.Key, pack.Source = component.ComponentKey, component.Source
	pack.SourcePackageID = component.Namespace + "-" + component.Name
	pack.Namespace, pack.Name, pack.DisplayName = component.Namespace, component.Name, component.DisplayName
	pack.Version, pack.DownloadURL, pack.LocalPath = component.Version, component.DownloadURL, component.LocalPath
	pack.ArtifactKind, pack.Dependencies = component.ArtifactKind, component.Dependencies
	pack.DependencyCount = int64(len(component.Dependencies))
	old.ID = 0
	return packageRecord(pack, old, now)
}

// componentRecord 职责：持久化组件版本、依赖和未接管坐标；使用：完成安装预检后；边界：只用于重新准备了产物的组件。
func componentRecord(component domain.Component, previous installed.ModInstalledComponent, untracked []string, now time.Time) (installed.ModInstalledComponent, error) {
	raw, err := json.Marshal(domain.ComponentReceipt{Component: component, UntrackedPaths: untracked})
	if err != nil {
		return installed.ModInstalledComponent{}, err
	}
	return installed.ModInstalledComponent{
		ID: previous.ID, ComponentKey: component.ComponentKey,
		Source: string(component.Source), SourceDependencyID: component.ComponentKey,
		Namespace: component.Namespace, Name: component.Name, DisplayName: component.DisplayName, Version: component.Version,
		DownloadURL: component.DownloadURL, PackageURL: previous.PackageURL, Description: previous.Description,
		ArtifactKind: string(component.ArtifactKind), LocalPath: component.LocalPath, Raw: raw, UpdatedAt: now,
	}, nil
}

// restoredComponentRecord 职责：保存复用时重新取得的直接依赖；使用：历史组件登记缺少清单时；边界：保留已有元数据和未接管路径。
func restoredComponentRecord(previous installed.ModInstalledComponent, dependencies []api.RemoteModDependencyDTO) (installed.ModInstalledComponent, bool, error) {
	if dependencies == nil || domain.FromInstalledComponent(previous).Dependencies != nil {
		return previous, false, nil
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(previous.Raw, &raw) != nil || raw == nil {
		raw = make(map[string]json.RawMessage)
	}
	for name := range raw {
		if strings.EqualFold(name, "Dependencies") {
			delete(raw, name)
		}
	}
	deps, err := json.Marshal(dependencies)
	if err != nil {
		return previous, false, err
	}
	raw["Dependencies"] = deps
	record, err := json.Marshal(raw)
	if err != nil {
		return previous, false, err
	}
	previous.Raw = record
	return previous, true, nil
}
