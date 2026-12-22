package v2

// 文件职责：安装 V2 远端包准备阶段解析出的 artifact 队列。
// 使用：InstallRemoteModPackageWithOptions 在准备完成后调用，逐个执行 installRemoteArtifact。
// 边界：只有纯缺失的复用组件允许重新规划，主包完成状态由 install_complete.go 负责。

import (
	modDependenceResponse "DysonSphereBox/apiDefinition/modDependence"
	sourceConstant "DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/v2/artifactinstall"
	"DysonSphereBox/helper/modDependence/installer/v2/cancel"
	"DysonSphereBox/helper/modDependence/installer/v2/conflictstate"
	"DysonSphereBox/helper/modDependence/installer/v2/copyfiles"
	cleanupEntry "DysonSphereBox/helper/modDependence/installer/v2/sessioncleanup/entry"
	marketplaceHelper "DysonSphereBox/helper/modDependence/marketplace"
	"DysonSphereBox/helper/modDependence/modownership"
	"context"
	"errors"
	"fmt"
	"strings"
)

// installRemoteArtifacts 安装全部 artifact 并返回组件结果。
// 职责：按解析顺序分配进度区间，处理可恢复冲突持久化和失败清理。
// 使用：InstallRemoteModPackageWithOptions 在 prepareRemotePackageInstall 成功后调用。
// 边界：冲突错误原样返回给服务层继续展示；非冲突错误触发会话清理后返回。
func installRemoteArtifacts(ctx context.Context, pack modDependenceResponse.RemoteModPackageDTO, options contract.InstallRemotePackageOptions, preparation *installPreparation) ([]contract.DependencyInstallResult, error) {
	// 全部依赖和主包完成预检后才切换，下一组件复用同一批次，不重新打开待恢复状态。
	prepared, paths, err := preparePackageFiles(ctx, pack.Key, options, preparation)
	if err != nil {
		if isInstallConflict(err) {
			if conflictErr := conflictstate.PersistConflict(pack, err, options); conflictErr != nil {
				return nil, cleanupEntry.CleanupFailed(pack.Key, fmt.Errorf("%w；保存冲突状态失败：%v", err, conflictErr))
			}
			return nil, err
		}
		return nil, cleanupEntry.CleanupFailed(pack.Key, err)
	}
	results := make([]contract.DependencyInstallResult, 0, len(preparation.artifacts))
	for index, artifact := range preparation.artifacts {
		if err := cleanupEntry.CheckCancelled(ctx, pack.Key); err != nil {
			return nil, err
		}
		artifactStart := 62 + index*28/len(preparation.artifacts)
		artifactEnd := 62 + (index+1)*28/len(preparation.artifacts)
		result, err := installRemoteArtifact(ctx, preparation.bufferDir, preparation.gameDir, pack, artifact, artifactStart, artifactEnd, prepared[index], paths[index])
		if err != nil {
			return nil, cleanupEntry.CleanupFailed(pack.Key, err)
		}
		results = append(results, result)
	}
	return results, nil
}

// preparePackageFiles 职责：整包预检并在首次写入前收齐来源确认。
// 使用：主包及其依赖共享同一次归属快照，纯缺失时在原队列中切换为正常安装。
// 边界：只回查原版本下载信息，不替换依赖关系，普通冲突继续时从头复核。
// 逻辑流：1. 核验复用组件 => 2. 纯缺失时补齐下载信息 => 3. 统一规划和预检待安装组件 => 4. 整批确认。
func preparePackageFiles(ctx context.Context, key string, options contract.InstallRemotePackageOptions, preparation *installPreparation) ([]*copyfiles.Prepared, []string, error) {
	batch, err := copyfiles.NewBatch(key)
	if err != nil {
		return nil, nil, err
	}
	count := len(preparation.artifacts)
	plans := make([]*copyfiles.Prepared, count)
	paths := make([]string, count)
	for i := range preparation.artifacts {
		item := &preparation.artifacts[i]
		start, end := 62+i*28/count, 62+(i+1)*28/count
		if item.ReuseExisting {
			_, err := batch.Prepare(ctx, nil, *item, options, start, end)
			if err == nil {
				continue
			}
			if !errors.Is(err, modownership.ErrManagedFileMissing) {
				return nil, nil, err
			}
			item.ReuseExisting = false
			if item.Source == sourceConstant.ModSourceThunderstore && strings.TrimSpace(item.DownloadURL) == "" {
				pack, err := marketplaceHelper.ResolveRemotePackage(ctx, item.ComponentKey)
				if err != nil {
					if cancelled := cancel.Check(ctx); cancelled != nil {
						return nil, nil, cancelled
					}
					return nil, nil, err
				}
				item.DownloadURL, item.ArtifactKind = pack.DownloadURL, pack.ArtifactKind
			}
		}
		files, path, err := artifactinstall.PlanFiles(ctx, preparation.bufferDir, preparation.gameDir, *item, 12+i*50/count, 12+(i+1)*50/count, installRemotePackageTestHooks.AfterPlannedFiles)
		if err != nil {
			return nil, nil, err
		}
		paths[i] = path
		plans[i], err = batch.Prepare(ctx, files, *item, options, start, end)
		if err != nil {
			return nil, nil, err
		}
	}
	return plans, paths, batch.Confirm(ctx)
}
