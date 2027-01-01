package environment

// 文件职责：创建蓝图文件夹并导入文件或蓝图码。
// 使用：环境页与工厂工具调用带操作记录的入口。
// 边界：写入客户端镜像，覆盖权限只由对应入口指定。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/blueprintlib"
	envpath "DysonSphereBox/helper/environment/pathops"
	"DysonSphereBox/helper/modDependence/fileops"
)

// CreateBlueprintFolder 创建客户端蓝图镜像文件夹。
// 职责：创建环境操作记录，并在 AppData/blueprints 下创建真实目录。
// 使用：蓝图标签点击“新建文件夹”时调用。
// 边界：只创建客户端镜像目录，不写入游戏蓝图目录。
// @MCP:tool
// @MCP:name create_blueprint_folder
// @MCP:group blueprint
// @MCP:description 在本地蓝图资源库中创建文件夹；parentId 为空表示根目录，不会启用或删除现有蓝图
// @MCP:displayName 创建蓝图文件夹
// @MCP:prompt 适用场景：当用户需要「创建蓝图文件夹」相关能力时使用。
// @MCP:prompt 使用规则：执行前确认必要参数与前置条件；按真实执行回执反馈结果，失败时说明原因，未获成功回执不得宣称完成。
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolCreateBlueprintFolder
// @MCP:param name {"maxLength":100,"minLength":1,"type":"string"}
// @MCP:param parentId {"default":"","maxLength":120,"type":"string"}
// @MCP:required name
func (service *EnvironmentManagerService) CreateBlueprintFolder(parentId string, name string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("create_folder", "blueprint", parentId, map[string]interface{}{
		"parentId": parentId,
		"name":     name,
	}, func() (EnvironmentOperationResult, error) {
		return service.createBlueprintFolderWithoutOperation(parentId, name)
	})
}

// createBlueprintFolderWithoutOperation 执行蓝图文件夹创建逻辑。
// 职责：校验名称并创建客户端镜像目录。
// 使用：CreateBlueprintFolder 登记操作后调用。
// 边界：不创建 operation 记录，不写入游戏蓝图目录。
func (service *EnvironmentManagerService) createBlueprintFolderWithoutOperation(parentId string, name string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	libraryRoot, err := resolver.LibraryRoot("blueprints")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	parentPath, err := blueprintlib.FolderPath(parentId)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	safeName, err := envpath.WindowsName(name)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	targetPath := filepath.Join(libraryRoot, filepath.FromSlash(parentPath), safeName)
	if err := os.MkdirAll(targetPath, 0755); err != nil {
		return EnvironmentOperationResult{}, fmt.Errorf("创建蓝图文件夹失败: %w", err)
	}
	page, err := service.ListBlueprints(parentId, "")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	return EnvironmentOperationResult{Message: "蓝图文件夹已创建", BlueprintPage: &page}, nil
}

// ImportBlueprintFiles 导入蓝图文件到客户端镜像目录。
// 职责：创建环境操作记录，并把用户选择的蓝图文件复制到当前蓝图文件夹。
// 使用：环境页蓝图工具栏导入文件时调用。
// 边界：目标同名且内容不同会返回冲突；不会写入游戏蓝图目录。
func (service *EnvironmentManagerService) ImportBlueprintFiles(parentId string, paths []string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("import", "blueprint", parentId, map[string]interface{}{
		"parentId": parentId,
		"paths":    paths,
	}, func() (EnvironmentOperationResult, error) {
		return service.importBlueprintFilesWithoutOperation(parentId, paths)
	})
}

// importBlueprintFilesWithoutOperation 执行蓝图文件导入逻辑。
// 职责：预检所有蓝图和说明文件，区分可解析蓝图与可保存文本。
// 使用：ImportBlueprintFiles 的操作回调；边界：按实际提交的摘要复核和计数，失败时仅撤销本批新增文件。
func (service *EnvironmentManagerService) importBlueprintFilesWithoutOperation(parentId string, paths []string) (EnvironmentOperationResult, error) {
	resolver := environmentHelper.Resolver{}
	libraryRoot, err := resolver.LibraryRoot("blueprints")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	parentPath, err := blueprintlib.FolderPath(parentId)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	targetRoot := filepath.Join(libraryRoot, filepath.FromSlash(parentPath))
	filteredPaths := make([]string, 0, len(paths))
	kinds := make(map[string]string, len(paths))
	for _, sourcePath := range paths {
		ext := strings.ToLower(filepath.Ext(sourcePath))
		if ext != ".txt" && ext != ".bp" && ext != ".json" {
			return EnvironmentOperationResult{}, fmt.Errorf("不支持的蓝图文件类型: %s", sourcePath)
		}
		kind, digest, err := environmentHelper.ValidateBlueprintFile(sourcePath)
		if err != nil {
			return EnvironmentOperationResult{}, fmt.Errorf("蓝图文件 %s 无效：%w", filepath.Base(sourcePath), err)
		}
		kinds[digest] = kind
		filteredPaths = append(filteredPaths, sourcePath)
	}
	if len(filteredPaths) == 0 {
		return EnvironmentOperationResult{}, fmt.Errorf("没有可导入的蓝图文件")
	}
	if err := fileops.EnsureSafeDirectory(libraryRoot, targetRoot); err != nil {
		return EnvironmentOperationResult{}, err
	}
	var page EnvironmentBlueprintPage
	blueprints, notes := 0, 0
	_, err = environmentHelper.ImportFilesIntoRootWithCommit(filteredPaths, targetRoot, func(plans []environmentHelper.ImportedFilePlan) error {
		for _, plan := range plans {
			kind, ok := kinds[plan.SHA256]
			if !ok {
				return fmt.Errorf("蓝图文件 %s 已变化，请重新选择", plan.RelativePath)
			}
			if kind == "" {
				notes++
			} else {
				blueprints++
			}
		}
		var refreshErr error
		page, refreshErr = service.ListBlueprints(parentId, "")
		return refreshErr
	})
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	message := fmt.Sprintf("已导入 %d 个蓝图文件", blueprints)
	if blueprints == 0 {
		message = fmt.Sprintf("已保存 %d 个文本说明", notes)
	} else if notes > 0 {
		message += fmt.Sprintf("，另保存 %d 个文本说明", notes)
	}
	return EnvironmentOperationResult{Message: message, BlueprintPage: &page}, nil
}

// QuickImportBlueprint 通过蓝图编码创建客户端蓝图文件。
// 职责：创建环境操作记录，并把用户输入的蓝图编码保存为 .txt 文件。
// 使用：环境页蓝图快速导入入口调用。
// 边界：只写入客户端镜像目录，不自动启用到游戏蓝图目录；同名且内容不同时返回冲突。
func (service *EnvironmentManagerService) QuickImportBlueprint(parentId string, name string, code string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("quick_import", "blueprint", parentId, map[string]interface{}{
		"parentId": parentId,
		"name":     name,
	}, func() (EnvironmentOperationResult, error) {
		return service.quickImportBlueprintWithoutOperation(parentId, name, code, false)
	})
}

// SaveGeneratedBlueprint 把生成的蓝图编码保存到客户端资源库。
// 职责：创建环境操作记录，并以覆盖方式写入同名 .txt 文件。
// 使用：量化工作台「存入蓝图库」调用；同一方案反复生成后保存应更新原文件。
// 边界：只写入客户端镜像目录，不自动启用到游戏蓝图目录；覆盖仅限同名文件，记录 overwrite 便于审计。
// @MCP:tool
// @MCP:name save_generated_blueprint
// @MCP:group blueprint
// @MCP:description 将已生成的蓝图任务保存到本地资源库；保存失败后可用同一 taskId 重试
// @MCP:displayName 保存生成蓝图
// @MCP:prompt 适用场景：当用户需要「保存生成蓝图」相关能力时使用。
// @MCP:prompt 使用规则：只能在对应生成任务成功后保存；保存失败可使用同一 taskId 重试，未成功前不得宣称已保存到资源库。
// @MCP:depends start_blueprint_generation
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive true
// @MCP:handler toolSaveGeneratedBlueprint
// @MCP:param name {"default":"","maxLength":100,"type":"string"}
// @MCP:param parentId {"default":"","maxLength":200,"type":"string"}
// @MCP:param taskId {"maxLength":80,"minLength":1,"type":"string"}
// @MCP:required taskId
func (service *EnvironmentManagerService) SaveGeneratedBlueprint(parentId string, name string, code string) (EnvironmentOperationResult, error) {
	return service.runRecordedEnvironmentOperation("save_generated", "blueprint", parentId, map[string]interface{}{
		"parentId":  parentId,
		"name":      name,
		"overwrite": true,
	}, func() (EnvironmentOperationResult, error) {
		return service.quickImportBlueprintWithoutOperation(parentId, name, code, true)
	})
}

// quickImportBlueprintWithoutOperation 执行蓝图编码快速导入逻辑。
// 职责：校验名称与编码并写入客户端镜像文件，普通说明明确提示为文本。
// 使用：QuickImportBlueprint 登记操作后调用。
// 边界：不创建 operation 记录，不保存完整蓝图编码到 operation。
func (service *EnvironmentManagerService) quickImportBlueprintWithoutOperation(parentId string, name string, code string, overwrite bool) (EnvironmentOperationResult, error) {
	kind, err := environmentHelper.ValidateBlueprintText(code)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	if overwrite && kind == "" {
		return EnvironmentOperationResult{}, fmt.Errorf("生成结果没有可解析的蓝图编码")
	}
	resolver := environmentHelper.Resolver{}
	libraryRoot, err := resolver.LibraryRoot("blueprints")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	parentPath, err := blueprintlib.FolderPath(parentId)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	safeName, err := envpath.WindowsName(name)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	targetRoot := filepath.Join(libraryRoot, filepath.FromSlash(parentPath))
	if err := fileops.EnsureSafeDirectory(libraryRoot, targetRoot); err != nil {
		return EnvironmentOperationResult{}, err
	}
	if _, err := environmentHelper.WriteTextFileIntoRootSafely(targetRoot, safeName+".txt", code, overwrite); err != nil {
		return EnvironmentOperationResult{}, err
	}
	page, err := service.ListBlueprints(parentId, "")
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	message := "蓝图已快速导入"
	if kind == "" {
		message = "已保存文本说明"
	} else if overwrite {
		message = fmt.Sprintf("蓝图「%s」已存入蓝图库", safeName)
	}
	relativePath := filepath.ToSlash(filepath.Join(parentPath, safeName+".txt"))
	for index := range page.Items {
		item := &page.Items[index]
		if item.Type == "blueprint" && strings.EqualFold(item.RelativePath, relativePath) {
			return EnvironmentOperationResult{Message: message, Blueprint: item, BlueprintPage: &page}, nil
		}
	}
	return EnvironmentOperationResult{}, fmt.Errorf("蓝图已写入，但未在资源库中找到保存的文件，请刷新蓝图库")
}
