package market

// 文件职责：在模组归属事务内发布社区库副本及便携索引。
// 使用：社区导入持有市场和模组写锁后；边界：任一步失败均按可恢复证据撤销本次发布。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	eh "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
)

const (
	modPreviousTree  = ".dsbox-market-previous"
	modPreviousIndex = ".dsbox-market-index-before"
)

// ModPublication 职责：持有单次社区模组的暂存及磁盘恢复证据；使用：索引锁内顺序登记范围、发布和收尾；边界：数据库事务由环境服务管理。
type ModPublication struct {
	// index 职责：提供本次索引快照和提交位置；使用：发布和恢复；边界：禁止跨索引锁持有。
	index *ImportIndex
	// plan 职责：固定核对过的来源与目标；使用：暂存后再次验证目标；边界：发布对象不得更换计划。
	plan ImportPlan
	// journal 职责：保存库目录和索引恢复的持久化证据；使用：登记范围和发布；边界：不以进程内标志判定数据库提交结果。
	journal *modImportJournal
}

// StageMod 职责：暂存模组并持久化库目录和旧索引证据；使用：环境操作编号已登记后；边界：失败即回收暂存，成功后由调用方按实际提交状态收尾。
func (idx *ImportIndex) StageMod(ctx context.Context, operationID uint, plan ImportPlan) (publication *ModPublication, err error) {
	if idx.loadedIndex == nil || idx.pending != nil || operationID == 0 ||
		plan.Reused || plan.ResourceType != "mod" || plan.ResourceID != idx.id || len(plan.TargetPaths) != 1 {
		return nil, fmt.Errorf("市场模组导入计划无效")
	}
	if plan.Previous != nil && (len(plan.Previous.TargetPaths) != 1 || !paths.Equal(plan.Previous.TargetPaths[0], plan.TargetPaths[0])) {
		return nil, fmt.Errorf("社区模组升级必须沿用原登记目录")
	}
	if err := plan.CheckTargets(); err != nil {
		return nil, err
	}
	if err := prepareRecordDirectory(idx.path, func(path string) error {
		return checkModIndexAccess(modIndexGuard{path, *idx.loadedIndex})
	}); err != nil {
		return nil, err
	}
	staged, releaseStage, err := stageMarketModSource(plan)
	if err != nil {
		return nil, err
	}
	defer func() {
		if publication == nil {
			err = errors.Join(err, releaseStage())
		}
	}()
	journal, err := idx.beginModPublication(ctx, operationID, plan, staged)
	if err != nil {
		return nil, err
	}
	return &ModPublication{index: idx, plan: plan, journal: journal}, nil
}

// StagedPath 职责：定位待发布库副本；使用：环境服务扫描及规划游戏同步；边界：路径由暂存证据固定。
func (publication *ModPublication) StagedPath() string {
	return filepath.Join(filepath.Dir(publication.plan.TargetPaths[0]), publication.journal.Stage, publication.journal.Target)
}

// BindRoot 职责：登记本次游戏变更的验证范围；使用：游戏文件操作前调用一次；边界：空根仅表示纯库导入，落盘失败不可发布。
func (publication *ModPublication) BindRoot(root string) error {
	journal := *publication.journal
	if journal.Scope != "" {
		return fmt.Errorf("社区模组恢复范围已登记")
	}
	if root == "" {
		root = modImportLibraryOnly
	}
	journal.Scope = root
	if !journal.valid() {
		return fmt.Errorf("社区模组恢复范围无效")
	}
	if err := journal.persist(publication.index.path); err != nil {
		return err
	}
	*publication.journal = journal
	return nil
}

// Finish 职责：按数据库提交结果撤销本次发布或回收备份；使用：提交或回滚后、释放索引锁前；边界：仍有冲突则保留跨进程恢复记录。
func (publication *ModPublication) Finish(committed bool) error {
	return publication.journal.reconcile(publication.index.path, committed)
}

// beginModPublication 职责：在任何正式发布前固定库树和旧索引证据；使用：单次事务准备；边界：备份及所有路径都留在受控库下。
func (idx *ImportIndex) beginModPublication(ctx context.Context, id uint, plan ImportPlan, staged string) (journal *modImportJournal, err error) {
	target := plan.TargetPaths[0]
	stage := filepath.Dir(staged)
	stageID, err := fileops.FileIdentity(stage)
	if err != nil {
		return nil, err
	}
	j := &modImportJournal{OperationID: id, Target: filepath.Base(target), Stage: filepath.Base(stage), StageID: stageID, Phase: modImportStaged}
	j.New, err = tree.Capture(ctx, staged)
	if err != nil {
		return nil, err
	}
	if err := plan.matchesContent(staged); err != nil {
		return nil, err
	}
	if err := syncStagedModFiles(ctx, staged, j.New); err != nil {
		return nil, err
	}
	if plan.Previous != nil {
		if plan.owner == nil || !plan.owner.sameObjects(plan.Previous.TargetPaths) {
			return nil, fmt.Errorf("原模组资源已被移动或重建")
		}
		j.Old, err = tree.Capture(ctx, target)
		if err != nil {
			return nil, err
		}
		if plan.owner.ModTreeProof != "" && modTreeProof(j.Old) != plan.owner.ModTreeProof {
			return nil, fmt.Errorf("原模组目录树已变化，已保留原件，请重新导入以另存新版")
		}
		if err := plan.Previous.CheckIntegrity(); err != nil {
			return nil, err
		}
	}
	j.OldIndex, err = readModIndexEvidence(idx.path)
	if err != nil {
		return nil, err
	}
	if j.OldIndex != *idx.loadedIndex {
		return nil, fmt.Errorf("读取后市场导入索引已变化，请重新导入")
	}
	backup := filepath.Join(stage, modPreviousIndex)
	if j.OldIndex.Digest != "" {
		file, err := os.OpenFile(backup, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		backupID, err := fileops.FileIdentity(backup)
		if err != nil {
			return nil, errors.Join(err, file.Close())
		}
		j.indexBackup = modIndexGuard{backup, modIndexEvidence{ID: backupID}}
		defer func() {
			if journal == nil {
				err = errors.Join(err, j.indexBackup.removeTemporary())
			}
		}()
		if err := copyModIndex(idx.path, file); err != nil {
			return nil, err
		}
		j.indexBackup.evidence.Digest = j.OldIndex.Digest
		if err := j.indexBackup.verify(); err != nil {
			return nil, err
		}
		j.IndexBackupID = backupID
	}
	file, err := os.CreateTemp(filepath.Dir(idx.path), ".imports-*.tmp")
	if err != nil {
		return nil, err
	}
	name := file.Name()
	j.PendingIndex = filepath.Base(name)
	j.PendingIndexID, err = fileops.FileIdentity(name)
	defer func() {
		if journal == nil {
			err = errors.Join(err, j.cleanupPendingIndex(idx.path))
		}
	}()
	if err := errors.Join(err, file.Close()); err != nil {
		return nil, err
	}
	if !j.valid() {
		return nil, fmt.Errorf("无法建立社区模组恢复证据")
	}
	if err := j.persist(idx.path); err != nil {
		return nil, err
	}
	return j, nil
}

// Publish 职责：排他发布新库副本和索引；使用：范围已登记且游戏文件计划进入落库阶段；边界：数据库提交前保留原库副本和原索引证据。
func (publication *ModPublication) Publish(ctx context.Context) error {
	j := publication.journal
	if j.Scope == "" {
		return fmt.Errorf("社区模组发布前缺少恢复范围")
	}
	plan, staged := publication.plan, publication.StagedPath()
	target := plan.TargetPaths[0]
	next := *j
	next.Phase = modImportPublishing
	if err := next.persist(publication.index.path); err != nil {
		return err
	}
	*j = next
	// 写日志可能因占用而等待，正式移动前重新核对新旧库目录。
	if err := plan.CheckTargets(); err != nil {
		return err
	}
	if _, err := verifyMarketModTree(ctx, staged, j.New); err != nil {
		return err
	}
	if len(j.Old) > 0 {
		if _, err := verifyMarketModTree(ctx, target, j.Old); err != nil {
			return err
		}
	}
	if len(j.Old) > 0 {
		backup := filepath.Join(filepath.Dir(staged), modPreviousTree)
		if err := fileops.MoveNew(target, backup); err != nil {
			return err
		}
		if _, err := verifyMarketModTree(ctx, backup, j.Old); err != nil {
			return err
		}
	}
	if err := fileops.MoveNew(staged, target); err != nil {
		return err
	}
	actual, err := verifyMarketModTree(ctx, target, j.New)
	if err != nil {
		return err
	}
	return publication.index.saveRecord(storedImport{
		LocalImportRecord: plan.LocalImportRecord,
		TargetIDs:         []string{actual[0].ID},
		Author:            plan.Author,
		Summary:           plan.Summary,
		ModTreeProof:      modTreeProof(actual),
	}, j)
}

// modTreeProof 职责：为完整目录结构、身份及内容生成一个固定指纹；使用：记录模组库发布结果；边界：公开市场资源摘要保持原格式。
func modTreeProof(entries []tree.Entry) string {
	hash := sha256.New()
	// Entry 只包含固定的字符串和布尔字段，写入内存摘要不会返回错误。
	_ = json.NewEncoder(hash).Encode(entries)
	return fmt.Sprintf("%x", hash.Sum(nil))
}

// writeIndex 职责：原子发布原有格式的便携索引；使用：库目录已发布的事务回调；边界：完成新索引的身份及指纹记录之前不替换旧索引。
func (j *modImportJournal) writeIndex(path string, rows []storedImport) error {
	if j.PendingIndexID == "" {
		return fmt.Errorf("缺少已预留的社区市场索引文件")
	}
	name := filepath.Join(filepath.Dir(path), j.PendingIndex)
	file, err := os.OpenFile(name, os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	opened, err := file.Stat()
	if err != nil {
		return errors.Join(err, file.Close())
	}
	current, err := os.Lstat(name)
	if err != nil || !os.SameFile(opened, current) || opened.Size() != 0 {
		return errors.Join(fmt.Errorf("预留的社区索引暂存文件已变化"), err, file.Close())
	}
	if id, err := fileops.FileIdentity(name); err != nil || id != j.PendingIndexID {
		return errors.Join(fmt.Errorf("社区索引暂存文件已被替换"), err, file.Close())
	}
	hash := sha256.New()
	err = json.NewEncoder(io.MultiWriter(file, hash)).Encode(rows)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	j.writtenIndex = modIndexEvidence{ID: j.PendingIndexID, Digest: fmt.Sprintf("%x", hash.Sum(nil))}
	source := modIndexGuard{name, j.writtenIndex}
	if err := source.verify(); err != nil {
		return err
	}
	next := *j
	next.NewIndex = j.writtenIndex
	if err := next.persist(path); err != nil {
		return err
	}
	*j = next
	return moveModIndexFile(source, modIndexGuard{path, j.OldIndex}, j.indexBackup)
}

// syncStagedModFiles 职责：在发布前同步待入库的文件内容；使用：已取得暂存树证据后；边界：只处理本次暂存中的普通文件，发布前还须复核整树。
func syncStagedModFiles(ctx context.Context, staged string, entries []tree.Entry) error {
	root, err := os.OpenRoot(staged)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, entry := range entries {
		if entry.Dir {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		file, err := root.OpenFile(entry.Relative, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		if err := errors.Join(file.Sync(), file.Close()); err != nil {
			return err
		}
	}
	return nil
}

// stageMarketModSource 职责：把校验过的下载资源复制到归属计划可读的同卷库目录；使用：下载与便携库可位于不同磁盘；边界：只撤回本次创建的暂存对象。
func stageMarketModSource(plan ImportPlan) (string, func() error, error) {
	root := filepath.Dir(plan.TargetPaths[0])
	if err := fileops.EnsureSafeDirectory(root, root); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(root, ".dsbox-write-market-mod-")
	if err != nil {
		return "", nil, err
	}
	name := filepath.Base(plan.TargetPaths[0])
	staged := filepath.Join(dir, name)
	var evidence []tree.Entry
	sources := []eh.ModImportSource{{Directory: plan.SourcePath, Name: name}}
	if err := eh.ImportModDirectories(sources, dir, dir, func(imported []eh.ImportedModDirectory) error {
		if !imported[0].Created {
			return fmt.Errorf("社区模组暂存位置已被占用：%s", staged)
		}
		var captureErr error
		evidence, captureErr = tree.Capture(context.Background(), staged)
		return captureErr
	}); err != nil {
		return "", nil, errors.Join(err, os.Remove(dir))
	}
	return staged, func() error {
		if err := tree.RemoveVerified(staged, evidence); err != nil {
			return err
		}
		return os.Remove(dir)
	}, nil
}
