package environment

// 文件职责：管理一次已核验的社区模组导入，从持锁恢复到提交与收尾。
// 使用：客户端市场服务在下载并复核会话后调用。
// 边界：本会话不注册 Wails，包和索引的磁盘证据由市场 helper 管理。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core"
	eh "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
	market "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/helper/system"
)

// ModImportSession 职责：在同一模组写入许可内完成社区导入；使用：每次已核验下载创建一个会话；边界：不持有可跨调用复用的锁或导入状态。
type ModImportSession struct {
	// environment 职责：复用环境管理的归属保护和操作审计；使用：单次 Go 内部会话；边界：不暴露给市场调用方。
	environment EnvironmentManagerService
}

// MarketModImportRequest 职责：提供已核验资源及索引身份；使用：市场服务调用会话；边界：下载文件的清理仍由市场持有。
type MarketModImportRequest struct {
	// Server 职责：区分索引中的来源服务器；使用：选名和重导；边界：调用前已复核会话。
	Server string
	// Resource 职责：保存已核验的资源摘要；使用：比较版本和生成导入计划；边界：只接受模组。
	Resource api.ResourceSummaryDTO
	// Download 职责：保存已核验的包文件；使用：会话同步读取；边界：不接管下载对象。
	Download *forum.VerifiedDownload
}

// MarketModImportResult 职责：返回市场生成回执需要的发布结果；使用：社区导入成功或提交后等待收尾；边界：不向市场暴露事务与恢复日志。
type MarketModImportResult struct {
	// Message 职责：提供完整导入回执；使用：市场提示和操作审计；边界：只描述已确认的发布和启用结果。
	Message string
	// Count 职责：记录导入或复用的资源数；使用：市场回执；边界：未提交时为零。
	Count int
	// Target 职责：保存选定库目录；使用：客户端内部定位发布结果；边界：复用时无新目标。
	Target string
	// Replaced 职责：标记原位升级；使用：市场回执；边界：必须已替换同一旧目录。
	Replaced bool
	// Preserved 职责：标记因已有资源而另存；使用：提示原件保留；边界：不授予原件归属。
	Preserved bool
	// KeptEnabled 职责：标记启用项原位更新后仍启用；使用：市场回执；边界：新导入模组保持未启用。
	KeptEnabled bool
}

// Import 职责：按模组许可、恢复、市场索引的顺序运行一次导入；使用：网络校验结束后；边界：索引内完成数据库事务和磁盘收尾后才释放许可。
func (session *ModImportSession) Import(ctx context.Context, request MarketModImportRequest) (MarketModImportResult, error) {
	if request.Resource.ResourceType != "mod" || request.Download == nil {
		return MarketModImportResult{}, market.Failure("invalid", "社区模组导入缺少已核验的模组包")
	}
	release, err := session.environment.acquireModWrite()
	if err != nil {
		return MarketModImportResult{}, err
	}
	defer release()
	if err := session.recoverImports(); err != nil {
		return MarketModImportResult{}, err
	}

	var result MarketModImportResult
	err = market.WithModImportIndex(request.Server, request.Resource.ID, func(index *market.ImportIndex) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var importErr error
		result, importErr = session.importIndexed(ctx, index, request)
		return importErr
	})
	return result, err
}

// importIndexed 职责：先核对原来源，再选择同版复用、原位替换或另存；使用：持有市场索引锁；边界：摘要、目录名或展示信息变化不能绕过来源保护。
func (session *ModImportSession) importIndexed(ctx context.Context, index *market.ImportIndex, request MarketModImportRequest) (MarketModImportResult, error) {
	if err := session.environment.checkLegacyModRecovery(); err != nil {
		return MarketModImportResult{}, err
	}
	if err := session.checkPreviousSource(index.PreviousModTarget()); err != nil {
		return MarketModImportResult{}, err
	}
	plan, err := index.PrepareModImport(request.Resource, request.Download, session.targetAvailable)
	if err != nil {
		return MarketModImportResult{}, err
	}
	if plan.Reused {
		if err := ctx.Err(); err != nil {
			return MarketModImportResult{}, err
		}
		if err := index.RefreshDisplayMeta(plan); err != nil {
			return MarketModImportResult{}, fmt.Errorf("更新本机导入展示信息失败：%w", err)
		}
		return MarketModImportResult{Count: plan.Count, Message: "本机已有完整的相同版本，已复用"}, nil
	}
	return session.publish(ctx, index, plan)
}

// publish 职责：登记环境操作、执行一次发布并报告结果；使用：锁内已选定单一库目标；边界：提交后收尾异常通过回执与日志报告。
func (session *ModImportSession) publish(ctx context.Context, index *market.ImportIndex, plan market.ImportPlan) (MarketModImportResult, error) {
	if len(plan.TargetPaths) != 1 {
		return MarketModImportResult{}, fmt.Errorf("社区模组导入缺少唯一的目标目录")
	}
	target := plan.TargetPaths[0]
	name := filepath.Base(target)
	audit := map[string]interface{}{"source": "market", "target": name}
	id, err := session.environment.recordEnvironmentOperationStart("import", "mod", "market:"+name, audit)
	if err != nil {
		return MarketModImportResult{}, err
	}
	defer activeEnvironmentOperations.releaseOperation(id)

	publication, err := index.StageMod(ctx, id, plan)
	commit := modImportCommit{
		operationID: id,
		target:      target,
		replacing:   plan.Previous != nil,
		publication: publication,
	}
	if err == nil {
		err = commit.execute(ctx, &session.environment)
	}
	if err != nil {
		if !commit.unknown {
			finishErr := session.environment.finishEnvironmentOperation(id, envOperationStatusFailed, err.Error(),
				operationDetailPayload{Plan: audit, Failure: map[string]interface{}{"message": err.Error()}})
			err = errors.Join(err, finishErr)
		}
		return MarketModImportResult{}, err
	}

	result := MarketModImportResult{
		Message:     commit.successMessage(),
		Count:       plan.Count,
		Target:      target,
		Replaced:    commit.replacing,
		Preserved:   plan.Preserved || plan.Renamed,
		KeptEnabled: commit.game != nil,
	}
	switch oldTarget := index.AmbiguousModTarget(); {
	case oldTarget != "":
		result.Message += fmt.Sprintf("，新版已另存为「%s」，尚未启用。旧目录「%s」的历史来源无法确认，原件和启用状态保持原样。请在环境管理中核对新副本，确认要切换时先安全停用当前来源，再启用新副本", name, filepath.Base(oldTarget))
	case result.Preserved:
		result.Message += "，已保留原有文件，本次导入为 " + name
	}
	if historyErr := session.environment.finishEnvironmentOperation(id, envOperationStatusSuccess, result.Message,
		operationDetailPayload{Plan: audit, Result: map[string]interface{}{"message": result.Message}}); historyErr != nil {
		result.Message += "。操作历史详情未能补写"
		system.RecordFailure("environment", "mod", "marketImportHistory", "社区模组导入操作历史详情未能补写", historyErr, audit)
	}
	market.Record("resource.import", plan.ResourceID)
	if cleanupErr := commit.publication.Finish(true); cleanupErr != nil {
		result.Message += "。备份清理未完成，请重新进入资源页重试"
		system.RecordFailure("environment", "mod", "marketImportCleanup", "社区模组导入备份清理失败", cleanupErr, audit)
	}
	return result, nil
}

// recoverImports 职责：清理上次社区导入并在必要时重试当前游戏根归属恢复；使用：取得模组许可后、取得索引锁前；边界：不忽略恢复证据冲突。
func (session *ModImportSession) recoverImports() error {
	db := core.GLOBAL.DB
	if err := market.RecoverModImports(db); err != nil {
		if retryErr := session.retryOwnership(); retryErr != nil {
			return fmt.Errorf("社区模组导入恢复未完成：%w", errors.Join(err, retryErr))
		}
		if err := market.RecoverModImports(db); err != nil {
			return fmt.Errorf("社区模组导入恢复未完成：%w", err)
		}
	}
	return nil
}

// retryOwnership 职责：重试当前游戏根内的归属恢复；使用：社区索引恢复或旧来源预检需要时；边界：保留异地、旧版及范围不明的保护。
func (session *ModImportSession) retryOwnership() error {
	root, err := modownership.CurrentRoot()
	if err != nil {
		return err
	}
	if err := session.environment.checkModFramework(root); err != nil {
		return err
	}
	if err := session.environment.checkLegacyModRecovery(); err != nil {
		return err
	}
	if err := modownership.RecoverForRoot(core.GLOBAL.DB, root); err != nil {
		return fmt.Errorf("%w。请重新进入“资源”页重试恢复", err)
	}
	return nil
}

// checkPreviousSource 职责：核对已登记库项的删除和来源暂停证据；使用：复用或选址前；边界：只用同资源的旧索引坐标查询，兼容全部接替来源。
func (session *ModImportSession) checkPreviousSource(target string) error {
	library, err := (eh.Resolver{}).LibraryRoot("plugins")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(target) || !paths.Equal(filepath.Dir(target), library) {
		return nil
	}
	id := eh.ModLibraryItemID(filepath.Base(target))
	if err := session.environment.checkPendingModDelete(id); err != nil {
		return err
	}
	status, err := modownership.ReadStatus(core.GLOBAL.DB)
	if err != nil {
		return err
	}
	if scopeErr := session.environment.checkModLibraryEvidence(status, id, target); scopeErr != nil {
		root, rootErr := modownership.CurrentRoot()
		if rootErr != nil || status.CheckReadyForRoot(root) == nil {
			return scopeErr
		}
		if err := session.retryOwnership(); err != nil {
			return err
		}
		status, err = modownership.ReadStatus(core.GLOBAL.DB)
		if err != nil {
			return err
		}
		if err := session.environment.checkModLibraryEvidence(status, id, target); err != nil {
			return err
		}
	}
	if paused, _ := status.LocalState(id); paused {
		return fmt.Errorf("请先卸载接替该副本的安装包以恢复原版，再更新")
	}
	return nil
}

// targetAvailable 职责：检查同名库项是否仍有旧的游戏归属；使用：市场 helper 已限定当前库根后选择另存目标；边界：只检查登记，不读写候选目录。
func (session *ModImportSession) targetAvailable(target string) (bool, error) {
	return session.environment.modLibraryNameAvailable(filepath.Base(target))
}
