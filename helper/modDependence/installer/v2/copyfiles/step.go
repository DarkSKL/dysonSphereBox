package copyfiles

// 文件职责：执行 V2 安装计划中的单个文件复制步骤。
// 使用：CopyPlannedFiles 在遍历 installplan.File 时调用，将冲突处理、备份、复制、manifest 追加集中在单文件边界。
// 边界：不主动回滚整个会话；冲突、进度和目标准备由同包独立文件维护，返回错误后由外层统一回滚。

import (
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/v2/cancel"
	"DysonSphereBox/helper/modDependence/installer/v2/installmanifest"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
	"DysonSphereBox/helper/modDependence/modownership"
	"fmt"
	"os"
)

// copyPlannedFile 复制单个规划文件并追加安装会话。
// 职责：检查取消状态、备份旧文件、先保存恢复证据再复制目标文件。
// 使用：CopyPlannedFiles 的文件循环逐项调用。
// 边界：跳过项在批次预检时移除；此处只发布前后摘要仍符合计划的文件。
// 逻辑流：1. 检查取消 => 2. 发送复制进度 => 3. 处理冲突 => 4. 备份并持久化 manifest => 5. 复制文件并返回受管清单。
func (session *copySession) copyPlannedFile(index int, totalFiles int, file installplan.File) error {
	if err := cancel.Check(session.ctx); err != nil {
		return err
	}

	session.emitProgress(index, totalFiles, file)
	if err := modownership.CheckRoot(session.root); err != nil {
		return err
	}
	if err := modownership.CheckDigest(file.TargetPath, file.BeforeSHA256); err != nil {
		return err
	}
	rollbackItem, preparedFile, err := session.prepareTargetFile(file)
	if err != nil {
		return err
	}
	// 先登记暂存对象身份，再执行同卷发布。进程在发布后退出也能准确识别本次文件。
	recorded := false
	err = modownership.PublishRecorded(session.ctx, session.root, preparedFile.TargetPath, preparedFile.SourcePath, preparedFile.BeforeSHA256, preparedFile.Sha256, func(id string) error {
		preparedFile.WrittenID, rollbackItem.WrittenID = id, id
		if err := installmanifest.AppendArtifact(session.packageKey, session.artifact.ComponentKey, []installplan.File{preparedFile}); err != nil {
			return err
		}
		recorded = true
		return nil
	})
	if err != nil {
		if !recorded && rollbackItem.BackupPath != "" {
			_ = os.Remove(rollbackItem.BackupPath)
		}
		return err
	}
	// 同名移动后 Windows 可能沿用旧目标的创建时间，先验证卷号、对象号和摘要，再保存最终完整标识。
	published, err := fileops.FileIdentity(preparedFile.TargetPath)
	if err != nil {
		return err
	}
	if !modownership.SamePublication(preparedFile.WrittenID, published) {
		return fmt.Errorf("发布后的目标文件已被替换：%s", preparedFile.RelativePath)
	}
	if err := modownership.CheckDigest(preparedFile.TargetPath, preparedFile.Sha256); err != nil {
		return err
	}
	preparedFile.WrittenID, rollbackItem.WrittenID = published, published
	// 只有本轮成功发布的文件才加入内存与持久化撤销清单。
	session.rollbackPlan = append(session.rollbackPlan, rollbackItem)
	if err := installmanifest.MarkPublished(preparedFile); err != nil {
		return err
	}
	if err := cancel.Check(session.ctx); err != nil {
		return err
	}
	if !preparedFile.Tracked {
		return nil
	}
	session.installableFiles = append(session.installableFiles, preparedFile)
	return nil
}
