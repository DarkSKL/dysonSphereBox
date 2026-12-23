package modownership

// 文件职责：在旧会话或框架恢复不完整时限定来源日志的恢复范围。
// 使用：由持有模组写入许可的恢复协调器调用；边界：只选择可恢复记录，文件操作仍由原有日志流程核验。

import (
	"errors"
	"fmt"
	"path/filepath"

	"gorm.io/gorm"
)

// RecoveryProtection 职责：携带仍未恢复的旧会话证据；使用：按包身份和物理目标核对日志；边界：范围不明时只允许已证明独立的暂存和退役回收。
type RecoveryProtection struct {
	// PackageKeys 保护主包、共享组件和版本替换涉及的完整键。
	PackageKeys []string
	// Paths 保存旧文件目标和仍可能被恢复使用的备份路径。
	Paths []string
	// UnknownWrites 表示旧会话未能给出完整的写入范围。
	UnknownWrites bool
}

// RecoverScoped 职责：逐条放行与旧会话及框架均无交叉的来源恢复；使用：前置恢复出现错误时；边界：保留无效日志、旧备份及无法确认范围的回滚。
// 逻辑流：读取来源证据 => 识别受保护日志 => 检查目标和备份编号交叉 => 沿用原恢复顺序和文件校验。
func RecoverScoped(db *gorm.DB, protection RecoveryProtection, checkFramework func(gameDir string) error) error {
	if db == nil {
		return errors.New("模组数据库尚未就绪")
	}
	journals, err := readJournals(db, preparing, pending, held, retired)
	if err != nil {
		return err
	}
	var backupBase string
	if len(protection.Paths) > 0 {
		backupBase, err = ownershipDataRoot()
		if err != nil {
			return err
		}
	}
	protected := make(map[uint]error)
	var deferred []*journal
	for _, j := range journals {
		cause := j.scopedRecoveryGuard(protection, backupBase)
		if cause == nil && checkFramework != nil && j.status != held {
			cause = checkFramework(filepath.Dir(j.Root))
		}
		if cause != nil {
			protected[j.id] = cause
			deferred = append(deferred, j)
		}
	}

	var failures []error
	err = recoverMatching(db, func(j *journal) bool {
		cause := protected[j.id]
		if cause == nil {
			cause = j.checkScopedOverlap(deferred)
		}
		if cause == nil {
			return true
		}
		issue := fmt.Errorf("模组恢复记录 %d 暂缓：%w", j.id, cause)
		if j.status == retired {
			j.reportRetiredCleanup(issue)
		} else {
			failures = append(failures, issue)
		}
		return false
	}, false)
	return errors.Join(err, errors.Join(failures...))
}

// scopedRecoveryGuard 职责：核对单条日志的旧会话归属和可触及路径；使用：选取恢复记录前；边界：准备和退役步骤只访问有身份校验的暂存及备份。
func (j *journal) scopedRecoveryGuard(protection RecoveryProtection, backupBase string) error {
	if j.problem != nil {
		return j.problem
	}
	for _, key := range protection.PackageKeys {
		if j.matchesPackage(key) {
			return fmt.Errorf("仍涉及未恢复的旧模组 %s", key)
		}
	}
	if j.status == pending && protection.UnknownWrites {
		return errors.New("旧安装的写入范围不明，已保留待回滚文件")
	}
	if j.status == pending && j.Version == 0 && j.Active == remote && j.PackageKey == "" && len(protection.PackageKeys) > 0 {
		return errors.New("旧远端日志缺少主包身份，无法核对与待恢复会话的关系")
	}
	storage := j.storageRoot()
	staging := filepath.Join(storage, ".dsbox-mod-"+j.token)
	backups := filepath.Join(backupBase, "environment", "mod-ownership", j.token)
	for _, path := range protection.Paths {
		if overlapPath(path, staging) || overlapPath(path, backups) {
			return fmt.Errorf("暂存或备份与旧安装路径 %s 交叉", path)
		}
		for _, file := range j.Files {
			if overlapPath(path, filepath.Join(storage, file.Path)) {
				return fmt.Errorf("文件目标与旧安装路径 %s 交叉", path)
			}
		}
	}
	return nil
}

// checkScopedOverlap 职责：保护暂缓日志的原件和共用槽位；使用：每条候选恢复前；边界：范围不明时禁止回滚实体，独有编号的暂存回收仍须通过原身份检查。
func (j *journal) checkScopedOverlap(deferred []*journal) error {
	for _, other := range deferred {
		if j.token == other.token || other.Root != "" && j.overlaps(other) ||
			j.status == pending && other.Root == "" && (other.status == pending || other.status == held) {
			return fmt.Errorf("与受保护的来源记录 %d 共享备份或目标范围", other.id)
		}
	}
	return nil
}
