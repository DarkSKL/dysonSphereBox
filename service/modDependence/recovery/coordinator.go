package recovery

// 文件职责：协调框架、旧安装、来源、社区库和任务的中断恢复。
// 使用：环境恢复入口调用，环境锁延迟到回调；边界：每轮只获取一次模组许可，只处理恢复证据。

import (
	"errors"
	"fmt"
	"path/filepath"

	market "DysonSphereBox/helper/market"
	framework "DysonSphereBox/helper/modDependence/bepinex/mutation"
	"DysonSphereBox/helper/modDependence/engine/legacy"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/stage"
	"DysonSphereBox/helper/modDependence/engine/task"
	"DysonSphereBox/helper/modDependence/gamepath"
	migration "DysonSphereBox/helper/modDependence/installer/migration/legacy"
	"DysonSphereBox/helper/modDependence/modownership"
	system "DysonSphereBox/helper/system"

	"gorm.io/gorm"
)

// Coordinator 职责：执行可重复的恢复顺序；使用：启动和运行中共用；边界：不缓存失败、不绑定 Wails。
type Coordinator struct {
	// repairedDB 职责：隔离不同数据库的旧布局检查；使用：仅在共享模组写入许可内；边界：仅记录已成功检查的数据库。
	repairedDB *gorm.DB
	// repairedRoots 职责：复用当前进程的旧布局检查结果；使用：待处理旧会话解决后重新检查；边界：失败和未配置的目录不缓存。
	repairedRoots map[string]bool
}

// Window 职责：说明本轮环境处理可用的恢复条件；使用：回调期间；边界：回调返回即释放写入许可。
type Window struct {
	// ModPermit 职责：标记模组写入许可；使用：复用已有锁；边界：不能传给异步流程。
	ModPermit bool
	// LibraryReady 职责：标记社区库证据已恢复；使用：恢复本机删除；边界：社区库不明时保留可能重叠的库项。
	LibraryReady bool
	// ModFilesReady 职责：标记所有模组实体恢复已完成；使用：放行普通模组恢复和状态复核；边界：任一前置异常时保留登记。
	ModFilesReady bool
}

// Run 职责：独占模组写入窗口并执行恢复，最后交还环境操作；使用：环境入口在回调内尝试获取环境锁；边界：市场索引步骤运行时不持环境锁，模组忙时仍恢复非模组资源。
// 逻辑流：1. 恢复框架 => 2. 迁移旧会话 => 3. 恢复来源文件 => 4. 恢复社区库 => 5. 收束任务 => 6. 修复稳定旧布局 => 7. 收束环境操作。
func (coordinator *Coordinator) Run(db *gorm.DB, finishEnvironment func(Window) error) error {
	release, err := task.Acquire()
	if errors.Is(err, task.ErrBusy) {
		return finishEnvironment(Window{})
	}
	if errors.Is(err, task.ErrDraining) {
		return nil
	}
	if err != nil {
		return err
	}
	defer release()
	// 组件准备目录从不参与游戏文件回滚。收尾仍持写入许可，失败只记诊断，下一轮可重试。
	defer func() {
		coordinator.report("modStageWorkspace", "回收中断的组件准备目录", stage.RecoverWorkspaces())
	}()
	if db == nil {
		return errors.New("模组数据库尚未就绪")
	}

	frameworkErr := coordinator.report("bepInEx", "恢复 BepInEx 文件", framework.Recover(db))
	var gameGuard func() error
	if frameworkErr != nil {
		// 框架日志可来自另一处游戏目录。同根或无法核实范围时保留重叠文件。
		gameGuard = func() error {
			root, err := modownership.CurrentRoot()
			if err != nil {
				return err
			}
			return framework.CheckPending(db, filepath.Dir(root))
		}
	}
	legacyErr := coordinator.report("legacyInstall", "恢复旧版模组安装", legacy.RecoverWithGameGuard(db, gameGuard))

	var currentFrameworkErr error
	if gameGuard != nil {
		currentFrameworkErr = gameGuard()
	}
	ownershipErr := coordinator.report("modOwnership", "恢复模组文件归属", coordinator.recoverOwnership(db, frameworkErr, legacyErr))

	// 社区恢复有自己的归属保护。即使旧记录或框架失败，便携库仍可处理无交叉证据的导入。
	marketErr := coordinator.report("marketModImport", "恢复社区模组导入", market.RecoverModImports(db))
	modFilesReady := errors.Join(currentFrameworkErr, legacyErr, ownershipErr, marketErr) == nil
	// 共享许可排除了在途任务。标记中断不会宣告文件已回滚，文件日志继续保护重试。
	taskErr := coordinator.report("modInstallTask", "收束中断的模组任务", task.Recover(db))
	var repairErr error
	if modFilesReady {
		repairErr = coordinator.report("legacyRepair", "修复历史模组文件布局", coordinator.repairLayout(db))
	} else {
		// 待恢复的旧会话可能还原一份裸露文件登记，下一次成功恢复后重新检查。
		coordinator.repairedRoots = nil
	}
	modErr := errors.Join(frameworkErr, legacyErr, ownershipErr, marketErr, taskErr, repairErr)
	envErr := finishEnvironment(Window{ModPermit: true, LibraryReady: marketErr == nil, ModFilesReady: modFilesReady})
	if modErr == nil {
		return envErr
	}
	return errors.Join(fmt.Errorf("%w。请确认原目录可访问、关闭游戏并解除占用后重新进入资源页；证据异常时请保留现场和备份", modErr), envErr)
}

// recoverOwnership 职责：按前置恢复结果选择来源恢复范围；使用：框架和旧安装步骤之后；边界：异常只限制相交记录，实体复核仍由归属层执行。
func (*Coordinator) recoverOwnership(db *gorm.DB, frameworkErr, legacyErr error) error {
	if frameworkErr == nil && legacyErr == nil {
		return modownership.Recover(db)
	}
	var scope modownership.RecoveryProtection
	if legacyErr != nil {
		var err error
		scope, err = legacy.UnresolvedOwnership(db)
		if err != nil {
			return err
		}
	}
	var checkFramework func(string) error
	if frameworkErr != nil {
		checkFramework = func(gameDir string) error { return framework.CheckPending(db, gameDir) }
	}
	return modownership.RecoverScoped(db, scope, checkFramework)
}

// repairLayout 职责：每个有效游戏根成功检查一次历史裸露文件；使用：实体恢复完成后；边界：失败后可重跑，路径切换会检查新目录。
func (coordinator *Coordinator) repairLayout(db *gorm.DB) error {
	root, err := modownership.CurrentRoot()
	if errors.Is(err, gamepath.ErrGameDirNotConfigured) {
		return nil
	}
	if err != nil {
		return err
	}
	if coordinator.repairedDB != db || coordinator.repairedRoots == nil {
		coordinator.repairedDB = db
		coordinator.repairedRoots = make(map[string]bool)
	}
	key := paths.NormalizeForCompare(root)
	if coordinator.repairedRoots[key] {
		return nil
	}
	if err := migration.RepairScopedBepInExFiles(); err != nil {
		return err
	}
	if err := modownership.CheckRoot(root); err != nil {
		return err
	}
	coordinator.repairedRoots[key] = true
	return nil
}

// report 职责：记录各恢复步骤失败并告知重试方法；使用：恢复编排；边界：原错误保留给环境页和调用方，日志不保存原始清单。
func (*Coordinator) report(event, action string, err error) error {
	if err == nil {
		return nil
	}
	wrapped := fmt.Errorf("%s失败：%w", action, err)
	system.RecordFailure("system", "recovery", event, action+"失败", wrapped, nil)
	return wrapped
}
