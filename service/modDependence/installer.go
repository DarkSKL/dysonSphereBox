package modDependence

// 文件职责：维护公开安装、继续、取消、卸载和列表接口。
// 使用：由 Wails 绑定、模组市场及资源页调用。
// 边界：公开 DTO 和方法签名保持兼容，内部阶段方法不对 Wails 暴露。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	modAPI "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/core/diagnostics"
	installAudit "DysonSphereBox/helper/modDependence/audit/install"
	bepinexMutation "DysonSphereBox/helper/modDependence/bepinex/mutation"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/engine/legacy"
	"DysonSphereBox/helper/modDependence/engine/registry"
	"DysonSphereBox/helper/modDependence/engine/resolve"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/gamepath"
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/modownership"
	"DysonSphereBox/helper/modDependence/updates"
	"gorm.io/gorm"
)

// InstallerService 职责：编排市场和手动 Mod 的完整安装及卸载；使用：Wails 和资源页；边界：实例不持有任务状态。
type InstallerService struct{}

// InstallRemotePackage 职责：安装指定来源的组件及其依赖；使用：市场安装和手动导入；边界：同版本且文件完整时可跳过。
// @MCP:tool
// @MCP:name install_mod
// @MCP:group mod
// @MCP:description 从 Thunderstore 解析并安装指定 Mod，支持取消
// @MCP:displayName 安装模组
// @MCP:prompt 适用场景：当用户需要「安装模组」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolInstallMod
// @MCP:param name {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:param namespace {"maxLength":100,"minLength":1,"type":"string"}
// @MCP:param version {"default":"","maxLength":64,"type":"string"}
// @MCP:required namespace,name
func (service *InstallerService) InstallRemotePackage(pack modAPI.RemoteModPackageDTO) (*contract.PackageInstallResult, error) {
	return service.runInstall(pack.Key, task.Intent{Pack: pack}, "")
}

// ContinueRemotePackageInstall 职责：提交当前文件冲突的处理决策；使用：冲突对话框；边界：继续时重新核对游戏根、版本及文件证据。
// @MCP:tool
// @MCP:name continue_install
// @MCP:group mod
// @MCP:description 继续处理安装冲突（overwrite 覆盖 / skip 跳过 / fail 失败）
// @MCP:displayName 继续安装冲突
// @MCP:prompt 适用场景：当用户需要「继续安装冲突」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认目标对象与影响范围，明确不可恢复风险；严格按真实执行回执反馈，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolContinueInstall
// @MCP:param action {"enum":["overwrite","skip","fail"],"type":"string"}
// @MCP:param packageKey {"maxLength":300,"minLength":1,"type":"string"}
// @MCP:required packageKey,action
func (service *InstallerService) ContinueRemotePackageInstall(packageKey, action string) (*contract.PackageInstallResult, error) {
	decision := contract.InstallConflictAction(action)
	switch decision {
	case contract.InstallConflictActionOverwrite, contract.InstallConflictActionSkip, contract.InstallConflictActionFail:
		return service.runInstall(strings.TrimSpace(packageKey), task.Intent{}, decision)
	default:
		err := fmt.Errorf("unsupported conflict action: %s", action)
		installAudit.RecordPackageFailure(packageKey, "continueInstall", "继续安装失败", err)
		return nil, err
	}
}

// CancelRemotePackageInstall 职责：取消指定包的安装或放弃其待确认冲突；使用：安装进度上的取消入口；边界：提交中的操作不可中止。
// @MCP:tool
// @MCP:name cancel_install
// @MCP:group mod
// @MCP:description 取消指定 packageKey 的安装
// @MCP:displayName 取消安装
// @MCP:prompt 适用场景：当用户需要「取消安装」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolCancelInstall
// @MCP:param packageKey {"maxLength":300,"minLength":1,"type":"string"}
// @MCP:required packageKey
func (service *InstallerService) CancelRemotePackageInstall(packageKey string) error {
	return task.Cancel(packageKey)
}

// ListInstalledPackageKeys 职责：列出活动安装的统一键；使用：市场卡片；边界：过滤未安装及暂停的条目。
func (service *InstallerService) ListInstalledPackageKeys() ([]string, error) {
	return registry.ListInstalledPackageKeys()
}

// ListInstalledPackages 职责：提供已安装包、组件及文件摘要；使用：资源页；边界：只查询稳定登记和备份状态。
// @MCP:tool
// @MCP:name list_installed_mods
// @MCP:group mod
// @MCP:description 查询已安装 Mod 列表（最多 100 条）
// @MCP:displayName 查询已安装模组
// @MCP:prompt 适用场景：当用户需要「查询已安装模组」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolListInstalledMods
func (service *InstallerService) ListInstalledPackages() ([]contract.InstalledPackageSummary, error) {
	return registry.ListInstalledPackageSummaries()
}

// ListInstallProgressSnapshots 职责：恢复活动、失败或冲突进度；使用：页面重载；边界：查询不会重启任务。
func (service *InstallerService) ListInstallProgressSnapshots() ([]contract.InstallProgressSnapshot, error) {
	return task.List()
}

// runInstall 职责：串联普通安装、更新及冲突继续；使用：三个公开安装入口；边界：只有资格检查通过后可替换已有的任务快照。
// 逻辑流：取得写入和取消句柄 => 验证旧记录及意图 => 按当前根预检 => 统一执行并记录最终审计。
func (service *InstallerService) runInstall(key string, intent task.Intent, decision contract.InstallConflictAction) (result *contract.PackageInstallResult, err error) {
	action := "安装 Mod 包"
	switch {
	case decision != "":
		action = "按用户决策继续安装"
	case intent.PreviousKey != "":
		action = "更新 Mod 包"
	}
	run, err := task.Begin(key, action, true)
	if err != nil {
		service.recordInstallFailure(nil, key, intent, decision, err)
		return nil, err
	}
	defer run.Close()
	defer service.finishInstallerRun(run, &result, &err, func(result *contract.PackageInstallResult, failure error) {
		if failure != nil {
			service.recordInstallFailure(run, key, intent, decision, failure)
			return
		}
		installAudit.RecordRemotePackageInstallSuccess(result, run)
	})

	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	// 终止只删除暂停记录，即使游戏目录、市场目录或旧会话已经不可用。
	if decision == contract.InstallConflictActionFail {
		if err := run.AbandonConflict(db); err != nil {
			return nil, err
		}
		return nil, task.ErrConflictAbandoned
	}
	if err := service.retryInstallerLegacyRecovery(db); err != nil {
		return nil, err
	}
	if decision != "" {
		intent, err = task.Continue(db, key, decision)
		if err != nil {
			return nil, err
		}
	}
	if intent.Pack.Key != "" {
		if err := domain.Validate(intent.Pack); err != nil {
			return nil, err
		}
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		return nil, err
	}
	if decision != "" {
		if intent.Root == "" {
			return nil, fmt.Errorf("安装冲突缺少游戏目录证据，请重新发起安装")
		}
		if err := intent.CheckRoot(root); err != nil {
			return nil, fmt.Errorf("游戏目录或冲突证据已变化，请切回原目录或放弃后重新安装: %w", err)
		}
		if decision == contract.InstallConflictActionOverwrite {
			// Continue 把本次证据放在末尾。只在当前根通过验证后探测实盘，拒绝时保留原冲突。
			confirmed := intent.ConfirmedFiles[len(intent.ConfirmedFiles)-1]
			if _, err := modownership.Relative(root, confirmed.TargetPath); err != nil {
				return nil, fmt.Errorf("无法覆盖当前模组目标，请检查目标或跳过: %w", err)
			}
		}
	}
	intent.Root = root
	if err := bepinexMutation.CheckAvailable(db, filepath.Dir(root)); err != nil {
		return nil, err
	}
	ownership, err := modownership.NewPlan(db, root)
	if err != nil {
		return nil, err
	}
	if err := ownership.GuardRemote(key); err != nil {
		return nil, err
	}
	catalog := resolve.NewCatalog()
	if intent.PreviousKey != "" {
		if err := ownership.GuardRemote(intent.PreviousKey); err != nil {
			return nil, err
		}
		run.Progress("prepare", "正在解析更新目标", 1, 0, 0, 0)
		current, err := updates.ResolveUpdateWithContext(run.Context(), intent.PreviousKey, key)
		if err != nil {
			return nil, err
		}
		if err := domain.Validate(current.Pack); err != nil {
			return nil, err
		}
		intent.Pack, intent.ForceRootReinstall = current.Pack, true
		catalog = current.Catalog
	}
	if intent.Pack.Key != key {
		return nil, fmt.Errorf("安装包 key 与任务不一致")
	}
	intent.Conflict = nil
	return service.executeInstall(run, db, intent, ownership, catalog, decision == "")
}

// retryInstallerLegacyRecovery 职责：在用户重试时收束已经可恢复的旧会话；使用：安装、更新及卸载持有共享许可后；边界：仍保护与当前根的框架恢复交叉的写入。
func (service *InstallerService) retryInstallerLegacyRecovery(db *gorm.DB) error {
	if err := legacy.CheckReady(db); err == nil {
		return nil
	}
	if err := legacy.RecoverWithGameGuard(db, func() error {
		root, err := modownership.CurrentRoot()
		if err != nil {
			return err
		}
		return bepinexMutation.CheckPending(db, filepath.Dir(root))
	}); err != nil {
		return fmt.Errorf("旧模组会话恢复失败，请核对原游戏目录和备份后重试：%w", err)
	}
	return legacy.CheckReady(db)
}

// finishInstallerRun 职责：先收束任务，再以最终结果写审计；使用：取得 Run 后直接 defer，在 Close 之前执行；边界：保留原始 panic 和故障收尾错误。
func (service *InstallerService) finishInstallerRun(run *task.Run, result **contract.PackageInstallResult, err *error, audit func(*contract.PackageInstallResult, error)) {
	cause := recover()
	if cause != nil {
		*result = nil
		if failure, ok := cause.(error); ok {
			*err = fmt.Errorf("模组操作异常：%w", failure)
		} else {
			*err = fmt.Errorf("模组操作异常：%s", diagnostics.CleanText(fmt.Sprint(cause)))
		}
	}
	*err = service.finishInstallerError(run, *err)
	audit(*result, *err)
	if cause != nil {
		panic(cause)
	}
}

// finishInstallerError 职责：统一服务失败出口；使用：有任务句柄的安装与卸载；边界：已持久化的冲突保持暂停，确认取消使用前端兼容错误。
func (service *InstallerService) finishInstallerError(run *task.Run, err error) error {
	var conflict *task.ConflictError
	if err == nil || errors.As(err, &conflict) {
		return err
	}
	if errors.Is(err, context.Canceled) && !errors.Is(err, fileops.ErrInstallCancelled) {
		err = errors.Join(fileops.ErrInstallCancelled, err)
	}
	return run.Fail(err)
}

// recordInstallFailure 职责：按公开入口写失败审计；使用：任务拒绝及执行失败；边界：取消和等待确认不属于普通失败。
func (service *InstallerService) recordInstallFailure(run *task.Run, key string, intent task.Intent, decision contract.InstallConflictAction, err error) {
	var conflict *task.ConflictError
	if !errors.Is(err, fileops.ErrRollbackFailed) &&
		(errors.Is(err, fileops.ErrInstallCancelled) || errors.Is(err, context.Canceled) ||
			errors.Is(err, task.ErrConflictAbandoned) || errors.As(err, &conflict)) {
		return
	}
	switch {
	case decision != "":
		installAudit.RecordPackageFailure(key, "continueInstall", "继续安装失败", err, run)
	case intent.Pack.Key != "" || intent.PreviousKey == "":
		installAudit.RecordRemotePackageInstallFailure(intent.Pack, err, run)
	default:
		installAudit.RecordPackageFailure(key, "updateInstall", "更新 Mod 包失败", err, run)
	}
}

// forgetInstallerTask 职责：提交没有文件变更的任务清理；使用：已装跳过或未装卸载；边界：封闭取消后才清理稳定结果对应的暂态。
func (service *InstallerService) forgetInstallerTask(run *task.Run, db *gorm.DB, key, root string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := run.Seal(); err != nil {
			return err
		}
		if err := gamepath.VerifyInTransaction(tx, filepath.Dir(root)); err != nil {
			return err
		}
		return task.Forget(tx, key)
	})
}
