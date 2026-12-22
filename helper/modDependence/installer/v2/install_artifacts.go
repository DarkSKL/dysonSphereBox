package v2

// 文件职责：安装 V2 远端包准备阶段解析出的 artifact 队列。
// 使用：InstallRemoteModPackageWithOptions 在准备完成后调用，逐个执行 installRemoteArtifact。
// 边界：只处理 artifact 队列错误分支；主包完成状态由 install_complete.go 负责。

import (
	modDependenceResponse "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/v2/artifactinstall"
	"DysonSphereBox/helper/modDependence/installer/v2/conflictstate"
	"DysonSphereBox/helper/modDependence/installer/v2/copyfiles"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
	cleanupEntry "DysonSphereBox/helper/modDependence/installer/v2/sessioncleanup/entry"
	"context"
	"fmt"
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

// preparePackageFiles 职责：整包预检并在首次写入前收齐来源确认。使用：主包及其依赖共享同一次归属快照。边界：普通冲突继续时从头复核，不复用旧授权。
func preparePackageFiles(ctx context.Context, key string, options contract.InstallRemotePackageOptions, preparation *installPreparation) ([]*copyfiles.Prepared, []string, error) {
	batch, err := copyfiles.NewBatch(key)
	if err != nil {
		return nil, nil, err
	}
	count := len(preparation.artifacts)
	plans := make([]*copyfiles.Prepared, count)
	paths := make([]string, count)
	for i, item := range preparation.artifacts {
		var files []installplan.File
		if !item.ReuseExisting {
			files, paths[i], err = artifactinstall.PlanFiles(ctx, preparation.bufferDir, preparation.gameDir, item, 12+i*50/count, 12+(i+1)*50/count, installRemotePackageTestHooks.AfterPlannedFiles)
			if err != nil {
				return nil, nil, err
			}
		}
		plans[i], err = batch.Prepare(ctx, files, item, options, 62+i*28/count, 62+(i+1)*28/count)
		if err != nil {
			return nil, nil, err
		}
	}
	return plans, paths, batch.Confirm(ctx)
}
