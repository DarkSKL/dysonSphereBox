package mutation

// 文件职责：准备同卷框架暂存、前向移动及按证据回滚。
// 使用：文件变更日志登记前后由 Run 调用，应用启动按同一证据恢复。
// 边界：正式路径移动不覆盖现有对象，不递归删除未知对象或链接。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/modownership"
	environment "DysonSphereBox/model/environment"
	"gorm.io/gorm"
)

// prepare 职责：核验旧目标并将新内容复制到私有同卷目录；使用：数据库登记前；边界：未登记前始终不移动游戏中的现有对象。
func prepare(ctx context.Context, gameDir string, changes []Change) (_ *journal, err error) {
	gameID, err := gameIdentity(gameDir)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(gameDir, stageStem)
	if err != nil {
		return nil, err
	}
	stageID, err := fileops.FileIdentity(stage)
	if err != nil {
		return nil, err
	}
	log := &journal{GameDir: gameDir, GameID: gameID, Stage: filepath.Base(stage), StageID: stageID, Moves: make([]move, 0, len(changes))}
	defer func() {
		if err != nil {
			err = errors.Join(err, log.discardPrepared())
		}
	}()
	staging, err := os.OpenRoot(stage)
	if err != nil {
		return nil, err
	}
	defer staging.Close()
	for index, change := range changes {
		if !allowedTarget(change.RelativePath) {
			return nil, fmt.Errorf("不允许写入框架目标 %s", change.RelativePath)
		}
		target := filepath.Join(gameDir, change.RelativePath)
		if err := checkParents(gameDir, target); err != nil {
			return nil, err
		}
		before, err := tree.Capture(ctx, target)
		if err != nil {
			return nil, err
		}
		if change.ExpectedDigest != nil {
			var digest string
			if len(before) > 0 && !before[0].Dir {
				digest = before[0].Digest
			}
			if (len(before) > 0 && before[0].Dir) || digest != *change.ExpectedDigest {
				return nil, fmt.Errorf("准备期间框架配置已发生变化，已保留原件: %s", target)
			}
		}
		log.Moves = append(log.Moves, move{Target: change.RelativePath, Before: before})
		if change.Source != "" {
			source, err := tree.Capture(ctx, change.Source)
			if err != nil {
				return nil, err
			}
			if len(source) == 0 || (len(before) != 0 && before[0].Dir != source[0].Dir) {
				return nil, fmt.Errorf("框架文件来源缺失或目标类型不匹配: %s", change.RelativePath)
			}
			path := log.slot(index, "new")
			log.Moves[index].After, err = log.copyPrepared(ctx, staging, filepath.Base(path), change.Source, source)
			if err != nil {
				return nil, err
			}
			if _, err := tree.Verify(ctx, path, log.Moves[index].After, false); err != nil {
				return nil, err
			}
		}
	}
	return log, log.validate()
}

// slot 职责：定位单项暂存对象；使用：发布、回滚和清理；边界：文件名由操作序号生成，不接收远端命名。
func (log *journal) slot(index int, direction string) string {
	return filepath.Join(log.GameDir, log.Stage, fmt.Sprintf("%d-%s", index, direction))
}

// publish 职责：依次把旧目标移入暂存并发布新对象；使用：数据库已登记恢复证据后；边界：任何移动失败由回滚处理，拒绝新占用和更换的对象。
func (log *journal) publish(ctx context.Context) error {
	for index, move := range log.Moves {
		if err := CheckCurrentGame(log.GameDir); err != nil {
			return err
		}
		if err := log.checkStage(false); err != nil {
			return err
		}
		target := filepath.Join(log.GameDir, move.Target)
		if err := checkParents(log.GameDir, target); err != nil {
			return err
		}
		if _, err := tree.Verify(ctx, target, move.Before, false); err != nil {
			return err
		}
		if len(move.Before) > 0 {
			for _, item := range move.Before {
				if err := checkDeleteAccess(filepath.Join(target, item.Relative)); err != nil {
					return err
				}
			}
			if err := fileops.MoveNew(target, log.slot(index, "old")); err != nil {
				return err
			}
		}
		if len(move.After) > 0 {
			source := log.slot(index, "new")
			if _, err := tree.Verify(ctx, source, move.After, false); err != nil {
				return err
			}
			if err := fileops.MoveNew(source, target); err != nil {
				return err
			}
		}
	}
	for index, move := range log.Moves {
		if err := verifyMoved(ctx, filepath.Join(log.GameDir, move.Target), move.After); err != nil {
			return err
		}
		if err := verifyMoved(ctx, log.slot(index, "old"), move.Before); err != nil {
			return err
		}
	}
	return nil
}

// rollback 职责：逆序恢复事务前文件；使用：发布失败、事务失败及启动恢复；边界：内容或对象身份变化时保留证据，禁止覆盖重建的用户文件。
func (log *journal) rollback(db *gorm.DB) error {
	var failures []error
	for index := len(log.Moves) - 1; index >= 0; index-- {
		if err := log.checkRecoveryStage(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if err := log.restore(index, log.Moves[index]); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("BepInEx 文件回滚未完成，已保留恢复证据: %w", errors.Join(failures...))
	}
	return log.finish(db)
}

// restore 职责：回滚单个目标的已发生移动；使用：按相反发布顺序处理；边界：只有已登记的新对象可从游戏位置移回暂存。
func (log *journal) restore(index int, move move) error {
	target := filepath.Join(log.GameDir, move.Target)
	if err := checkParents(log.GameDir, target); err != nil {
		return err
	}
	ctx := context.Background()
	old := log.slot(index, "old")
	backup, err := tree.Capture(ctx, old)
	if err != nil {
		return err
	}
	if len(move.Before) > 0 && len(backup) == 0 {
		return verifyMoved(ctx, target, move.Before)
	}
	if !slices.EqualFunc(backup, move.Before, sameMovedEntry) {
		return fmt.Errorf("原始框架备份已被替换: %s", move.Target)
	}
	current, err := tree.Capture(ctx, target)
	if err != nil {
		return err
	}
	if len(current) > 0 {
		if !slices.EqualFunc(current, move.After, sameMovedEntry) {
			return fmt.Errorf("目标已出现其他文件，未覆盖: %s", target)
		}
		if err := fileops.MoveNew(target, log.slot(index, "new")); err != nil {
			return err
		}
	}
	if len(backup) > 0 {
		return fileops.MoveNew(old, target)
	}
	return nil
}

// finish 职责：清除已证实属于本次操作的暂存文件，最后清除数据库证据；使用：成功提交或原文件已恢复；边界：可重入，未知对象会阻止释放恢复证据。
func (log *journal) finish(db *gorm.DB) error {
	for index, move := range log.Moves {
		if err := log.checkRecoveryStage(); err != nil {
			return err
		}
		if err := removeMoved(log.slot(index, "new"), move.After); err != nil {
			return err
		}
		if log.state == committed {
			if err := removeMoved(log.slot(index, "old"), move.Before); err != nil {
				return err
			}
		}
	}
	if err := log.checkRecoveryStage(); err != nil {
		return err
	}
	if err := log.removeEmptyStage(); err != nil {
		return err
	}
	return db.Where("id = ? AND operation = ? AND status = ?", log.id, operation, log.state).Delete(&environment.EnvOperation{}).Error
}

// verifyMoved 职责：重新核对已知同卷移动后的树；使用：框架移动确认和恢复；边界：只容忍 Windows 为原卷同一文件编号保留旧创建时间。
func verifyMoved(ctx context.Context, path string, expected []tree.Entry) error {
	current, err := tree.Capture(ctx, path)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(current, expected, sameMovedEntry) {
		return fmt.Errorf("框架同卷移动的对象或内容已变化，已保留: %s", path)
	}
	return nil
}

// sameMovedEntry 职责：检验同卷移动前后的完整证据；使用：仅框架事务自己的暂存和目标；边界：必须仍为原卷、原对象编号、原内容与类型。
func sameMovedEntry(a, b tree.Entry) bool {
	return a.Relative == b.Relative && a.Dir == b.Dir && a.Digest == b.Digest && modownership.SamePublication(a.ID, b.ID)
}

// removeMoved 职责：确认暂存对象仍来自已知移动，再以完整当期证据交给共享回收；使用：框架提交与回滚后；边界：允许已清除项，陌生或替换的对象会阻止回收。
func removeMoved(path string, expected []tree.Entry) error {
	current, err := tree.Capture(context.Background(), path)
	if err != nil {
		return err
	}
	byPath := make(map[string]tree.Entry, len(expected))
	for _, item := range expected {
		byPath[item.Relative] = item
	}
	for _, item := range current {
		if !sameMovedEntry(item, byPath[item.Relative]) {
			return fmt.Errorf("框架暂存含未知对象，已保留: %s", filepath.Join(path, item.Relative))
		}
	}
	return tree.RemoveVerified(path, current)
}

// discardPrepared 职责：登记失败后回收尚未发布的新副本；使用：恢复记录未能持久化时；边界：只删除有对象证据的新文件，不清理数据库证据。
func (log *journal) discardPrepared() error {
	if err := log.checkStage(true); err != nil {
		return err
	}
	var failures []error
	for index, move := range log.Moves {
		if len(move.After) > 0 {
			if err := tree.RemoveVerified(log.slot(index, "new"), move.After); err != nil {
				failures = append(failures, err)
			}
		}
	}
	if err := log.checkStage(true); err != nil {
		return errors.Join(append(failures, err)...)
	}
	if err := log.removeEmptyStage(); err != nil {
		failures = append(failures, fmt.Errorf("BepInEx 暂存未清空，已保留剩余文件: %w", err))
	}
	return errors.Join(failures...)
}

// removeEmptyStage 职责：以创建时的身份回收空暂存目录。使用：准备失败或事务收尾。边界：目录身份不符或仍含任何文件时保留现场。
func (log *journal) removeEmptyStage() error {
	return tree.RemoveVerified(filepath.Join(log.GameDir, log.Stage), []tree.Entry{{Relative: ".", ID: log.StageID, Dir: true}})
}

// checkRecoveryStage 职责：恢复前先核对当前已选目录和进程，再核实原对象；使用：逆操作和清理；边界：不得在 SQLite 事务内调用。
// 暂存目录完全清除后仍可依据日志检查回滚是否已经完成。
func (log *journal) checkRecoveryStage() error {
	if err := CheckCurrentGame(log.GameDir); err != nil {
		return err
	}
	return log.checkStage(true)
}

// checkStage 职责：复核游戏根和同卷暂存目录身份；使用：发布、回滚和清理前；边界：仅清理或恢复时允许暂存已在上次操作中完整移除。
func (log *journal) checkStage(allowMissing bool) error {
	id, err := gameIdentity(log.GameDir)
	if err != nil {
		return err
	}
	if id != log.GameID {
		return errors.New("原始游戏目录已被替换，未执行 BepInEx 恢复")
	}
	stage := filepath.Join(log.GameDir, log.Stage)
	id, err = fileops.FileIdentity(stage)
	if os.IsNotExist(err) && allowMissing {
		return nil
	}
	if err != nil {
		return err
	}
	if id != log.StageID {
		return errors.New("BepInEx 暂存目录已被替换")
	}
	return nil
}

// checkParents 职责：确认根下的全部目标父路径为普通目录；使用：正式移动和恢复之前；边界：不创建父目录，不跟随链接或重解析点。
func checkParents(root, target string) error {
	rel, err := filepath.Rel(root, filepath.Dir(target))
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("框架目录超出游戏根: %s", target)
	}
	current := root
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		current = filepath.Join(current, part)
		if _, err := fileops.FileIdentity(current); err != nil {
			return err
		}
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("框架目标的父路径不是目录: %s", current)
		}
	}
	return nil
}
