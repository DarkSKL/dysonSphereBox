package modownership

// 文件职责：回收准备阶段已登记的文件与目录。使用：未发生发布的日志退役之后。
// 边界：根据持久凭据核验身份，保留外部对象和内容未知的部分副本。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// emptyPreparationDigest 职责：识别已登记的未填充文件；使用：准备回收；边界：仍须匹配对象身份。
const emptyPreparationDigest = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// discardPreparation 职责：分别回收同卷暂存与独立备份；使用：退役准备日志；边界：一处异常不妨碍回收另一处已核验的对象。
func (j *journal) discardPreparation(db *gorm.DB, protected map[int]bool) error {
	evidence, err := j.readPreparation(db)
	if err != nil {
		return err
	}
	stageRoot := j.storageRoot()
	stageDir := filepath.Join(stageRoot, ".dsbox-mod-"+j.token)
	var stageErr error
	if j.Mirror != nil {
		stageErr = j.Mirror.checkRoot()
	} else {
		stageErr = CheckRoot(j.Root)
	}
	if stageErr == nil {
		stageErr = j.discardPreparationFiles(stageRoot, stageDir, evidence.StagingID, ".new", evidence.Slots, nil)
	}
	base, err := ownershipDataRoot()
	if err != nil {
		return errors.Join(stageErr, err)
	}
	backupDir := filepath.Join(base, "environment", "mod-ownership", j.token)
	return errors.Join(stageErr, j.discardPreparationFiles(base, backupDir, evidence.BackupDirID, ".bak", evidence.Slots, protected))
}

// discardPreparationFiles 职责：逐项回收同一目录的已登记空槽和完整副本；使用：准备日志清理；边界：只派生主清单内的路径，不遍历目录补认文件。
func (j *journal) discardPreparationFiles(root, dir, dirID, suffix string, slots []preparationSlot, protected map[int]bool) error {
	if err := checkPreparationDirectory(root, dir, dirID); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var failures []error
	for i, f := range j.Files {
		hash, id := f.After, slots[i].NewID
		if suffix == ".bak" {
			if protected[i] {
				continue
			}
			hash, id = f.Before, slots[i].BackupID
		}
		if hash == "" {
			continue
		}
		if err := checkPreparationDirectory(root, dir, dirID); err != nil {
			return errors.Join(errors.Join(failures...), err)
		}
		path := filepath.Join(dir, strconv.Itoa(i)+suffix)
		if err := removePreparationFile(root, path, hash, id); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) != 0 || len(protected) != 0 {
		return errors.Join(failures...)
	}
	return removePreparationDirectory(root, dir, dirID)
}

// checkPreparationDirectory 职责：核对准备目录和受控路径链；使用：读写及回收前；边界：缺失、非目录和重新占用均由调用方区别处理。
func checkPreparationDirectory(root, dir, id string) error {
	if err := checkChain(root, dir); err != nil && !errors.Is(err, errTargetDirectory) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("模组准备目录被其他对象占用，已保留：%s", dir)
	}
	return checkPreparationIdentity(dir, id)
}

// removePreparationDirectory 职责：删除已登记且为空的准备目录；使用：回收末尾和凭据保存失败时；边界：系统拒绝删除含未知内容的目录。
func removePreparationDirectory(root, dir, id string) error {
	err := checkPreparationDirectory(root, dir, id)
	if err == nil {
		err = os.Remove(dir)
	}
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// removePreparationFile 职责：删除身份匹配的空槽或完整副本；使用：准备阶段退役回收；边界：非空内容还须匹配计划摘要。
func removePreparationFile(root, path, hash, id string) error {
	if err := checkChain(root, path); err != nil {
		return err
	}
	if err := checkPreparationIdentity(path, id); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	digest, err := Digest(path)
	if err != nil || digest == "" {
		return err
	}
	if digest != emptyPreparationDigest && !strings.EqualFold(digest, hash) {
		return fmt.Errorf("模组准备文件内容已变化或未完成，已保留：%s", path)
	}
	if err := checkPreparationIdentity(path, id); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
