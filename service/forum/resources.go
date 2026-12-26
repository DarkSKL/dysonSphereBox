package forum

// 文件职责：复核论坛资源并导入蓝图、存档和模组。
// 使用：资源卡片按当前会话读取元数据和蓝图编码，用户确认后执行导入。
// 边界：沿用论坛下载校验和错误码，实际落盘委托环境管理服务，不改变资源归属规则。

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
	forumHelper "DysonSphereBox/helper/forum"
	"DysonSphereBox/service/environment"
)

// GetResource 重新核对并返回单个可见资源的最新元数据。
// 职责：在打开市场模组或执行获取动作前向服务端确认资源尚未下架。
// 使用：点击 Thunderstore 模组卡打开市场前调用。
// 边界：已下架资源由服务端返回 notFound。
func (service *ForumService) GetResource(input api.ResourceActionRequest) (api.Resource, error) {
	call, err := forumHelper.IDInput(input.SessionKey, input.ResourceID)
	if err != nil {
		return api.Resource{}, err
	}
	return forumHelper.DoJSON[api.Resource](service.callerContext(), api.ResourceAPI, call)
}

// FetchBlueprintCode 复核蓝图资源可用性并返回可复制或预览的蓝图编码。
// 职责：单次复核资源后兼容 inline 蓝图编码与托管 .txt 蓝图文件，托管文件复用同会话下载并执行长度、SHA-256 与 UTF-8 校验。
// 使用：蓝图资源卡点击「复制编码」或加载平面预览时调用。
// 边界：已下架蓝图拒绝获取；托管临时文件读取后立即清理。
func (service *ForumService) FetchBlueprintCode(input api.ResourceActionRequest) (api.BlueprintCodeResult, error) {
	ctx := service.callerContext()
	verified, err := forumHelper.VerifyResource(ctx, input.SessionKey, input.ResourceID, "blueprint")
	if err != nil {
		return api.BlueprintCodeResult{}, err
	}
	resource := verified.Resource
	if resource.Source == "inline" {
		if strings.TrimSpace(resource.BlueprintCode) == "" {
			return api.BlueprintCodeResult{}, forumHelper.InvalidInput("蓝图编码为空")
		}
		return api.BlueprintCodeResult{Name: resource.Name, BlueprintCode: resource.BlueprintCode}, nil
	}

	download, err := forumHelper.DownloadCapturedFile(ctx, verified, ".txt")
	if err != nil {
		return api.BlueprintCodeResult{}, err
	}
	defer download.Cleanup()

	raw, err := os.ReadFile(download.FilePath)
	if err != nil || !utf8.Valid(raw) || strings.TrimSpace(string(raw)) == "" {
		return api.BlueprintCodeResult{}, forumHelper.InvalidInput("下载的蓝图文件不是有效的 UTF-8 文本")
	}
	return api.BlueprintCodeResult{Name: download.Resource.Name, BlueprintCode: string(raw)}, nil
}

// ImportBlueprint 复核蓝图资源并导入到客户端蓝图库。
// 职责：单次复核资源后复用 EnvironmentManagerService 的 QuickImportBlueprint（内联）或 ImportBlueprintFiles（托管文件）导入并保留既有冲突保护。
// 使用：蓝图资源卡点击「导入蓝图库」时调用。
// 边界：仅导入到客户端蓝图镜像库，不直接覆盖游戏蓝图目录；同名异内容时返回冲突提示。
// 逻辑流：1. 单次复核资源可用性 => 2. 内联编码直接 QuickImportBlueprint / 托管文件同会话下载校验后 ImportBlueprintFiles => 3. 清理临时目录并记录操作日志。
func (service *ForumService) ImportBlueprint(input api.ResourceActionRequest) (api.ResourceImportResult, error) {
	ctx := service.callerContext()
	verified, err := forumHelper.VerifyResource(ctx, input.SessionKey, input.ResourceID, "blueprint")
	if err != nil {
		return api.ResourceImportResult{}, err
	}
	resource := verified.Resource

	envService := &environment.EnvironmentManagerService{}
	if resource.Source == "inline" {
		opResult, err := envService.QuickImportBlueprint("", resource.Name, resource.BlueprintCode)
		if err != nil {
			return api.ResourceImportResult{}, service.wrapImportError("蓝图", resource.Name, err)
		}
		forumHelper.RecordAction("importBlueprint", "导入论坛蓝图", "已将内联蓝图导入本地蓝图库", map[string]interface{}{
			"resourceId": resource.ID,
			"name":       resource.Name,
			"source":     resource.Source,
		})
		return api.ResourceImportResult{
			Message: opResult.Message,
			Name:    resource.Name,
			Type:    resource.Type,
			Source:  resource.Source,
		}, nil
	}

	download, err := forumHelper.DownloadCapturedFile(ctx, verified, ".txt")
	if err != nil {
		return api.ResourceImportResult{}, err
	}
	defer download.Cleanup()

	opResult, err := envService.ImportBlueprintFiles("", []string{download.FilePath})
	if err != nil {
		return api.ResourceImportResult{}, service.wrapImportError("蓝图", filepath.Base(download.FilePath), err)
	}
	forumHelper.RecordAction("importBlueprint", "导入论坛蓝图", "已将托管蓝图校验并导入本地蓝图库", map[string]interface{}{
		"resourceId": download.Resource.ID,
		"name":       download.Resource.Name,
		"source":     download.Resource.Source,
	})
	return api.ResourceImportResult{
		Message: opResult.Message,
		Name:    download.Resource.Name,
		Type:    download.Resource.Type,
		Source:  download.Resource.Source,
	}, nil
}

// ImportSave 下载校验论坛托管存档并导入游戏存档目录。
// 职责：先复核资源可用性并校验长度与 SHA-256，再复用 EnvironmentManagerService.ImportSaves 完成安全复制与冲突保护。
// 使用：存档资源卡点击「下载并导入存档」时调用。
// 边界：目标存在同名异内容存档时返回 importConflict 错误并保留原文件；下载临时文件自动清理。
func (service *ForumService) ImportSave(input api.ResourceActionRequest) (api.ResourceImportResult, error) {
	download, err := forumHelper.DownloadVerifiedFile(service.callerContext(), input.SessionKey, input.ResourceID, "save", ".dsv")
	if err != nil {
		return api.ResourceImportResult{}, err
	}
	defer download.Cleanup()

	envService := &environment.EnvironmentManagerService{}
	opResult, err := envService.ImportSaves([]string{download.FilePath})
	if err != nil {
		return api.ResourceImportResult{}, service.wrapImportError("存档", filepath.Base(download.FilePath), err)
	}
	forumHelper.RecordAction("importSave", "导入论坛存档", "已将托管存档校验并导入本地存档目录", map[string]interface{}{
		"resourceId": download.Resource.ID,
		"name":       download.Resource.Name,
		"size":       download.Resource.Size,
	})
	return api.ResourceImportResult{
		Message: opResult.Message,
		Name:    download.Resource.Name,
		Type:    download.Resource.Type,
		Source:  download.Resource.Source,
	}, nil
}

// ImportMod 下载校验论坛托管模组压缩包并导入本地 Mod 资源库。
// 职责：先复核资源可用性并校验长度与 SHA-256，再复用 EnvironmentManagerService.ImportMod 完成安全导入。
// 使用：托管模组（upload）资源卡点击「下载并导入模组」时调用。
// 边界：不自动启用到游戏目录；冲突或格式不支持时返回明确错误并清理临时文件。
func (service *ForumService) ImportMod(input api.ResourceActionRequest) (api.ResourceImportResult, error) {
	download, err := forumHelper.DownloadVerifiedFile(service.callerContext(), input.SessionKey, input.ResourceID, "mod", ".zip")
	if err != nil {
		return api.ResourceImportResult{}, err
	}
	defer download.Cleanup()

	envService := &environment.EnvironmentManagerService{}
	opResult, err := envService.ImportMod([]string{download.FilePath})
	if err != nil {
		return api.ResourceImportResult{}, service.wrapImportError("模组", filepath.Base(download.FilePath), err)
	}
	forumHelper.RecordAction("importMod", "导入论坛模组", "已将托管模组校验并导入本地模组库", map[string]interface{}{
		"resourceId": download.Resource.ID,
		"name":       download.Resource.Name,
		"size":       download.Resource.Size,
	})
	return api.ResourceImportResult{
		Message: opResult.Message,
		Name:    download.Resource.Name,
		Type:    download.Resource.Type,
		Source:  download.Resource.Source,
	}, nil
}

// wrapImportError 将环境管理服务的导入错误转换为带原因码的论坛结构化错误。
// 职责：识别同名异内容冲突并向前端保留清晰说明。
// 使用：ImportBlueprint、ImportSave 和 ImportMod 失败分支调用。
// 边界：冲突场景返回 importConflict，其余导入失败返回 importFailed。
func (service *ForumService) wrapImportError(kind, name string, err error) error {
	prefix := kind + "「" + name + "」导入失败"
	message := strings.TrimSpace(err.Error())
	if strings.Contains(message, "冲突") || strings.Contains(message, "已存在") || strings.Contains(message, "不同") {
		return forumHelper.ImportFailure("importConflict", prefix+"，本地存在同名资源："+message)
	}
	if message == "" {
		return forumHelper.ImportFailure("importFailed", prefix)
	}
	return forumHelper.ImportFailure("importFailed", prefix+"："+message)
}
