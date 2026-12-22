package market

// 文件职责：把下载结果转成具有预期指纹的本地来源。
// 使用：在任何临时禁用、原件移走之前校验五类市场资源。
// 边界：只在验证过的下载临时区解包，不创建市场索引，不访问游戏目录。

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
	env "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
)

// prepareSource 职责：固定本次入库的目标名称、展示信息和内容证据。使用：导入计划先核实摘要和正文，再做归属判断。
// 边界：内联文本按最终写入字节取摘要，文件必须位于本次下载根，归档摘要与解包后目录指纹分开保存。
// 逻辑流：校验资源和来源 => 校验实际内容 => 按需在临时区完整解包 => 返回可用于选名的基名和计划。
func prepareSource(r api.ResourceSummaryDTO, code string, file *forum.VerifiedDownload) (ImportPlan, string, error) {
	plan := ImportPlan{
		LocalImportRecord: LocalImportRecord{
			ResourceID: r.ID, ResourceType: r.ResourceType, Title: strings.TrimSpace(r.Title), FileName: r.FileName,
			VersionNumber: r.VersionNumber, VersionLabel: strings.TrimSpace(r.VersionLabel),
		},
		Author:  strings.TrimSpace(r.Author.NickName),
		Summary: strings.TrimSpace(r.Summary),
		Count:   1,
	}
	if plan.Author == "" {
		plan.Author = strings.TrimSpace(r.Author.Username)
	}
	if !ValidKind(r.ResourceType) || r.ID == 0 || r.VersionNumber < 0 {
		return plan, "", fmt.Errorf("资源类型、编号或版本无效")
	}
	if file == nil {
		value, err := InlineCode(r.ResourceType, code)
		if err != nil {
			return plan, "", err
		}
		plan.Code = value
		plan.FileName = ""
		plan.SHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
		return plan, forum.SanitizeDownloadFilename(r.Title, r.ResourceType, ".txt"), nil
	}
	if !filepath.IsAbs(file.TempDir) || filepath.Dir(file.FilePath) != filepath.Clean(file.TempDir) || filepath.Clean(file.FilePath) != file.FilePath {
		return plan, "", fmt.Errorf("资源来源不在本次下载目录中")
	}
	ext := filepath.Ext(file.FilePath)
	if !ValidExtension(r.ResourceType, ext) || !strings.EqualFold(ext, filepath.Ext(r.FileName)) {
		return plan, "", fmt.Errorf("下载文件类型与市场资源不符")
	}
	info, err := os.Lstat(file.FilePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || (r.FileSize > 0 && info.Size() != r.FileSize) {
		return plan, "", fmt.Errorf("下载文件无效或长度已发生变化")
	}
	plan.SHA256, err = FileSHA256(file.FilePath)
	if err != nil {
		return plan, "", err
	}
	if r.SHA256 == "" || !strings.EqualFold(plan.SHA256, r.SHA256) {
		return plan, "", Failure("checksumMismatch", "下载文件摘要不符，请刷新后重试")
	}
	plan.SourcePath = file.FilePath
	name := filepath.Base(file.FilePath)
	switch {
	case plan.directory():
		// 目录在临时区一次性完成完整解包，输入不合规时旧版及其启用状态尚未变动。
		stage, err := os.MkdirTemp(file.TempDir, "extract-")
		if err != nil {
			return plan, "", err
		}
		if r.ResourceType == "mod" {
			if err := env.ExtractZipToDirectorySafely(file.FilePath, stage); err != nil {
				return plan, "", err
			}
			plan.SourcePath, name, _, err = env.PrepareModImportDirWithTitle(stage, file.FilePath, r.Title)
			if err != nil {
				return plan, "", err
			}
		} else {
			pack, err := env.ImportBlueprintPack(stage, file.FilePath, r.Title)
			if err != nil {
				return plan, "", err
			}
			plan.SourcePath, name, plan.Count = pack.FolderPath, pack.FolderName, pack.Count
		}
		plan.TreeSHA256, err = HashImportTree(plan.SourcePath)
		if err != nil {
			return plan, "", err
		}
	case r.ResourceType == "blueprint":
		data, err := os.ReadFile(plan.SourcePath)
		if err != nil || !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" || strings.ContainsRune(string(data), 0) || env.ParseBlueprintIconHeader(string(data)).BlueprintKind == "sphere" {
			return plan, "", Failure("invalidFile", "蓝图必须为有效 UTF-8 文本")
		}
	case r.ResourceType == "shell":
		plan.Code, err = env.ReadShellFile(plan.SourcePath)
		if err != nil {
			return plan, "", err
		}
	case r.ResourceType == "save":
		members, err := env.SaveBundlePaths(plan.SourcePath)
		if err != nil || len(members) != 1 {
			return plan, "", fmt.Errorf("市场存档必须是独立的 .dsv 文件")
		}
	}
	return plan, name, nil
}
