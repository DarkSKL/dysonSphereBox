package uninstall

// 文件职责：识别当前游戏的 BepInEx 及 Doorstop 卸载目标，交由同卷事务处理。
// 使用：服务层收到用户明确卸载框架的操作后调用。
// 边界：只处理当前游戏的目录和有归属证据的 Doorstop 文件，数据库清理由服务提供。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/bepinex/config"
	"DysonSphereBox/helper/modDependence/bepinex/contract"
	"DysonSphereBox/helper/modDependence/bepinex/mutation"
	bepinexStatus "DysonSphereBox/helper/modDependence/bepinex/status"
	"DysonSphereBox/helper/modDependence/engine/legacy"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/gamepath"
	"DysonSphereBox/helper/modDependence/modownership"
	"gorm.io/gorm"
)

// UninstallBepInEx 职责：移除已确认的框架根和 Doorstop 文件，并与关联记录一起提交；使用：持共享写锁的框架服务；边界：DB 失败还原文件，提交后清理失败时返回已提交的结果及恢复错误。
func UninstallBepInEx(db *gorm.DB, gameDir string, apply func(*gorm.DB) error) (*contract.BepInExUninstallResult, error) {
	if err := mutation.CheckAvailable(db, gameDir); err != nil {
		return nil, err
	}
	if err := mutation.CheckCurrentGame(gameDir); err != nil {
		return nil, err
	}
	root := filepath.Join(gameDir, "BepInEx")
	if err := modownership.CheckFrameworkRemovalForRoot(db, root); err != nil {
		return nil, err
	}
	changes, err := plan(gameDir)
	if err != nil {
		return nil, err
	}
	result := &contract.BepInExUninstallResult{GameDir: gameDir, RemovedPaths: []string{}}
	if len(changes) == 0 {
		return ClearMissingRecords(db, gameDir, apply)
	}
	committed, err := mutation.Run(context.Background(), db, gameDir, changes, nil, func(tx *gorm.DB) error {
		if err := modownership.CheckFrameworkRemovalForRoot(tx, root); err != nil {
			return err
		}
		if apply != nil {
			return apply(tx)
		}
		return nil
	})
	if !committed {
		return nil, err
	}
	for _, change := range changes {
		result.RemovedPaths = append(result.RemovedPaths, filepath.Join(gameDir, change.RelativePath))
	}
	result.Removed, result.Message = true, "BepInEx 与相关 Mod 依赖已卸载"
	result.Status = bepinexStatus.CheckBepInExStatus(gameDir)
	return result, err
}

// CheckMissingRecords 职责：核对当前根的登记清理条件；使用：状态提示和清理事务；边界：只读目录、配置和恢复证据，不准备或移动任何文件。
func CheckMissingRecords(tx *gorm.DB, gameDir string) error {
	if err := mutation.CheckAvailable(tx, gameDir); err != nil {
		return err
	}
	if err := gamepath.VerifyInTransaction(tx, gameDir); err != nil {
		return err
	}
	if err := checkMissingFrameworkFiles(gameDir); err != nil {
		return err
	}
	if err := legacy.CheckReady(tx); err != nil {
		return err
	}
	return modownership.CheckFrameworkRemovalForRoot(tx, filepath.Join(gameDir, "BepInEx"))
}

// ClearMissingRecords 职责：在确认文件确实缺失时原子清理当前根关联登记；使用：设置页仅登记清理或普通卸载发现无文件；边界：事务中发现新文件即回滚数据库。
func ClearMissingRecords(db *gorm.DB, gameDir string, apply func(*gorm.DB) error) (*contract.BepInExUninstallResult, error) {
	if db == nil {
		return nil, fmt.Errorf("BepInEx 操作需要已初始化的数据库")
	}
	root := filepath.Join(gameDir, "BepInEx")
	if err := modownership.CheckGameNotRunning(root); err != nil {
		return nil, err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := CheckMissingRecords(tx, gameDir); err != nil {
			return err
		}
		gameID, err := fileops.FileIdentity(gameDir)
		if err != nil {
			return err
		}
		if apply != nil {
			if err := apply(tx); err != nil {
				return err
			}
		}
		if err := gamepath.VerifyInTransaction(tx, gameDir); err != nil {
			return err
		}
		if err := modownership.CheckFrameworkRemovalForRoot(tx, root); err != nil {
			return err
		}
		if err := modownership.CheckGameNotRunning(root); err != nil {
			return err
		}
		if currentID, err := fileops.FileIdentity(gameDir); err != nil || currentID != gameID {
			return fmt.Errorf("游戏目录在登记清理期间已变化，请重新确认")
		}
		return checkMissingFrameworkFiles(gameDir)
	})
	if err != nil {
		return nil, err
	}
	return &contract.BepInExUninstallResult{
		GameDir: gameDir, Skipped: true, Message: "未检测到可卸载的 BepInEx 文件或登记",
		RemovedPaths: []string{}, Status: bepinexStatus.CheckBepInExStatus(gameDir),
	}, nil
}

// checkMissingFrameworkFiles 职责：判定框架目录和本根加载文件均已缺失；使用：仅登记清理；边界：保留可辨认的其他注入配置，存在占位或归属不明的加载文件时拒绝清理。
func checkMissingFrameworkFiles(gameDir string) error {
	if exists, err := checkKind(filepath.Join(gameDir, "BepInEx"), true); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("BepInEx 目录仍存在，请重新确认并选择完整卸载")
	}
	const ini = "doorstop_config.ini"
	var present bool
	var hasConfig bool
	for _, name := range []string{ini, "winhttp.dll", ".doorstop_version"} {
		exists, err := checkKind(filepath.Join(gameDir, name), false)
		if err != nil {
			return err
		}
		present = present || exists
		if name == ini {
			hasConfig = exists
		}
	}
	if !present {
		return nil
	}
	if hasConfig {
		configured, belongs, err := config.DoorstopTarget(gameDir)
		if err != nil {
			return err
		}
		if configured && !belongs {
			return nil
		}
	}
	return fmt.Errorf("游戏目录仍有 BepInEx 加载文件或归属不明的 Doorstop 文件，请核对后重新确认")
}

// plan 职责：识别明确属于框架的真实目标；使用：卸载事务开始前；边界：保留通用说明文件及为其他注入目标配置的 Doorstop。
func plan(gameDir string) ([]mutation.Change, error) {
	changes := make([]mutation.Change, 0, 4)
	bepPath := filepath.Join(gameDir, "BepInEx")
	bepExists, err := checkKind(bepPath, true)
	if err != nil {
		return nil, err
	}
	if bepExists {
		changes = append(changes, mutation.Change{RelativePath: "BepInEx"})
	}
	ini := filepath.Join(gameDir, "doorstop_config.ini")
	iniExists, err := checkKind(ini, false)
	if err != nil {
		return nil, err
	}
	var iniDigest string
	if iniExists {
		iniDigest, _, err = paths.SHA256(ini)
		if err != nil {
			return nil, err
		}
		configured, belongs, err := config.DoorstopTarget(gameDir)
		if err != nil {
			return nil, err
		}
		if configured && !belongs {
			return changes, nil
		}
		bepExists = bepExists || belongs
	}
	if !bepExists {
		return changes, nil
	}
	if iniExists {
		changes = append(changes, mutation.Change{RelativePath: "doorstop_config.ini", ExpectedDigest: &iniDigest})
	}
	for _, name := range []string{"winhttp.dll", ".doorstop_version"} {
		exists, err := checkKind(filepath.Join(gameDir, name), false)
		if err != nil {
			return nil, err
		}
		if exists {
			changes = append(changes, mutation.Change{RelativePath: name})
		}
	}
	return changes, nil
}

// checkKind 职责：核验预期的文件或目录对象类型；使用：框架卸载选目标；边界：缺失可跳过，链接、重解析点、特殊或不同类型的对象拒绝处理。
func checkKind(path string, directory bool) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.IsDir() != directory {
		return false, fmt.Errorf("BepInEx 卸载目标类型不匹配: %s", path)
	}
	_, err = fileops.FileIdentity(path)
	return err == nil, err
}
