package modownership

// 文件职责：把来源切换和文件变更的撤销证据存入现有环境操作表。
// 使用：持有 operationguard 时先备案、备份再落盘，在业务事务内确认或释放。
// 边界：备份目录独立于 V2 会话缓存。普通环境操作恢复不处理这里的专用状态。

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	em "DysonSphereBox/model/environment"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// 专用操作及状态。职责：区别于环境操作的 running 等通用状态。使用：准备、持有、回收。边界：业务事务提交前不得丢弃备份。
const (
	operation = "mod_source_switch"
	preparing = "preparing_backup"
	pending   = "restore_pending"
	held      = "source_backup"
	retired   = "backup_retired"
	local     = "本机资源"
	remote    = "Thunderstore"
)

// change 职责：记录目标变更。使用：备份按下标命名，恢复按摘要判断。边界：来源路径只在内存中参与复制。
type change struct {
	// Path 是相对当前 BepInEx 的受控目标。
	Path string `json:"path"`
	// Before 或 After 为空时，表示对应时点文件应不存在。
	Before string `json:"before"`
	After  string `json:"after"`
	// WrittenID 是同卷暂存对象的卷号、文件号与创建时间，保证崩溃恢复不接管同内容外部文件。
	WrittenID string `json:"writtenId,omitempty"`
	source    string
}

// journal 职责：记录切换双方、所属游戏根及落盘前后的证据。使用：保存在 EnvOperation.DetailJSON。边界：只持久化相对目标，不能指定任意备份目录。
type journal struct {
	// Root 是绑定的原游戏 BepInEx 绝对根。
	Root string `json:"root"`
	// Active 是切换后的来源，空值表示普通可撤销写入。
	Active string `json:"active,omitempty"`
	// LocalID 区分具体本机资源，PackageKey 和 ComponentKey 分别标记主包及被切换的组件。
	LocalID      string `json:"localId,omitempty"`
	PackageKey   string `json:"packageKey,omitempty"`
	ComponentKey string `json:"componentKey,omitempty"`
	// Files 是提交前已确定顺序的目标集，不包含已有配置。
	Files []change `json:"files"`
	// id、token 和状态来自操作表的独立列，不信任 JSON 指定的文件名。
	id     uint
	token  string
	status string
}

// readJournals 职责：加载指定阶段的切换证据。使用：列表、写入预检、恢复。边界：损坏的证据不能被默认为无归属。
func readJournals(db *gorm.DB, statuses ...string) ([]*journal, error) {
	var rows []em.EnvOperation
	if err := db.Where("operation = ? AND kind = ? AND status IN ?", operation, "mod", statuses).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	list := make([]*journal, 0, len(rows))
	for _, row := range rows {
		j := &journal{id: row.ID, token: row.ItemID, status: row.Status}
		if err := json.Unmarshal(row.DetailJSON, j); err != nil {
			return nil, fmt.Errorf("读取模组切换证据失败：%w", err)
		}
		if !filepath.IsAbs(j.Root) || len(j.token) != 26 || strings.Trim(j.token, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" || len(j.Files) == 0 ||
			(j.Active != "" && j.Active != local && j.Active != remote) {
			return nil, fmt.Errorf("模组切换证据异常，已停止操作（%d）", j.id)
		}
		list = append(list, j)
	}
	return list, nil
}

// path 职责：派生独立、固定的本机备份路径。使用：按清单序号访问。边界：不信任来源包和用户文件名。
func (j *journal) path(index int) (string, error) {
	base, err := (environment.Resolver{}).AppDataRoot()
	if err != nil {
		return "", err
	}
	path := filepath.Join(base, "environment", "mod-ownership", j.token, fmt.Sprintf("%d.bak", index))
	return path, checkChain(base, path)
}

// transition 职责：在调用方事务中切换操作状态。使用：提交、回滚和释放。边界：状态已变或记录丢失时拒绝继续。
func (j *journal) transition(tx *gorm.DB, next string) error {
	res := tx.Model(&em.EnvOperation{}).Where("id = ? AND operation = ? AND status = ?", j.id, operation, j.status).Update("status", next)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("模组切换状态已变化，请重新操作")
	}
	return nil
}

// stage 职责：先形成可恢复证据，再执行所有计划写入。使用：来源暂停与本机更新、卸载共用。边界：外层按逆序撤销失败步骤。
// 逻辑流：登记准备状态，逐一核验并备份，提交待撤销状态后重新核对目标并写入。
func (j *journal) stage(ctx context.Context, db *gorm.DB) error {
	if err := CheckRoot(j.Root); err != nil {
		return err
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	row := em.EnvOperation{Operation: operation, Kind: "mod", ItemID: rand.Text(), Status: preparing, Message: "模组文件变更备份", DetailJSON: datatypes.JSON(raw)}
	if err := db.Create(&row).Error; err != nil {
		return err
	}
	j.id, j.token, j.status = row.ID, row.ItemID, preparing
	for i, f := range j.Files {
		if err := ctx.Err(); err != nil {
			return fileops.ErrInstallCancelled
		}
		dst := filepath.Join(j.Root, f.Path)
		rel, err := Relative(j.Root, dst)
		if err != nil {
			return err
		}
		if IsConfig(rel) && f.Before != "" {
			return fmt.Errorf("已有配置不可替换：%s", rel)
		}
		if err := CheckDigest(dst, f.Before); err != nil {
			return err
		}
		if f.Before == "" {
			continue
		}
		path, err := j.path(i)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		reserved, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err := reserved.Close(); err != nil {
			return err
		}
		if err := fileops.CopyFileWithContext(ctx, dst, path, 0600); err != nil {
			return err
		}
		if err := CheckDigest(path, f.Before); err != nil {
			return fmt.Errorf("备份校验失败：%w", err)
		}
	}
	if err := j.transition(db, pending); err != nil {
		return err
	}
	j.status = pending
	if err := CheckRoot(j.Root); err != nil {
		return err
	}
	for i, f := range j.Files {
		if ctx.Err() != nil {
			return fileops.ErrInstallCancelled
		}
		dst := filepath.Join(j.Root, f.Path)
		if f.After == "" {
			if err := RemoveVerified(j.Root, dst, f.Before); err != nil {
				return err
			}
		} else if err := PublishRecorded(ctx, j.Root, dst, f.source, f.Before, f.After, func(id string) error {
			j.Files[i].WrittenID = id
			body, err := json.Marshal(j)
			if err != nil {
				return err
			}
			res := db.Model(&em.EnvOperation{}).Where("id = ? AND operation = ? AND status = ?", j.id, operation, pending).Update("detail_json", datatypes.JSON(body))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return fmt.Errorf("模组备份记录发生变化")
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// discard 职责：回收已完成撤销或已被事务释放的备份。使用：成功提交之后调用。边界：只删清单中的备份与空目录，清理失败留待启动重试。
func (j *journal) discard(db *gorm.DB) error {
	if j.id == 0 {
		return nil
	}
	var dir string
	for i, f := range j.Files {
		if f.Before == "" {
			continue
		}
		path, err := j.path(i)
		if err != nil {
			return err
		}
		dir = filepath.Dir(path)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if dir != "" {
		if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return db.Where("id = ? AND operation = ? AND status IN ?", j.id, operation, []string{retired, preparing}).Delete(&em.EnvOperation{}).Error
}

// undo 职责：仅在现状仍符合本轮写入证据时撤销。使用：回滚或重启恢复。边界：已恢复可重试，用户改写的文件和旧备份一并保留。
func (j *journal) undo(db *gorm.DB) error {
	if j.id == 0 || j.status == preparing || j.status == retired {
		return j.discard(db)
	}
	if j.status != pending {
		return fmt.Errorf("不能撤销已提交的来源切换")
	}
	if err := CheckRoot(j.Root); err != nil {
		return err
	}
	var failures []error
	for i := len(j.Files) - 1; i >= 0; i-- {
		if err := j.restore(i); err != nil {
			failures = append(failures, err)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return err
	}
	if err := j.transition(db, retired); err != nil {
		return err
	}
	j.status = retired
	return j.discard(db)
}

// restore 职责：按单个目标的前后摘要逆转一次写入。使用：undo 逆序调用。边界：已有配置不回写，外部改动不覆盖。
func (j *journal) restore(i int) error {
	f := j.Files[i]
	target := filepath.Join(j.Root, f.Path)
	rel, err := Relative(j.Root, target)
	if err != nil {
		return err
	}
	current, err := Digest(target)
	if err != nil || strings.EqualFold(current, f.Before) {
		return err
	}
	if f.After != "" && current != "" {
		id, err := fileops.FileIdentity(target)
		if err != nil {
			return err
		}
		if !SamePublication(f.WrittenID, id) {
			if f.Before == "" {
				return nil
			}
			return fmt.Errorf("恢复目标已被外部替换，已保留备份：%s", rel)
		}
	}
	if !strings.EqualFold(current, f.After) {
		return fmt.Errorf("恢复时发现文件被修改，已保留文件与备份：%s", rel)
	}
	if f.Before == "" {
		return RemoveVerified(j.Root, target, f.After)
	}
	if IsConfig(rel) {
		return fmt.Errorf("拒绝恢复覆盖用户配置：%s", rel)
	}
	path, err := j.path(i)
	if err != nil {
		return err
	}
	return Publish(context.Background(), j.Root, target, path, current, f.Before)
}

// ownsPath 职责：检查备份目标是否与新计划重叠。使用：阻止第三方夺取预留路径。边界：按 Windows 路径语义比较。
func (j *journal) ownsPath(path string) bool {
	for _, file := range j.Files {
		if installpath.Equal(filepath.Join(j.Root, file.Path), path) {
			return true
		}
	}
	return false
}
