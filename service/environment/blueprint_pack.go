package environment

// 文件职责：将蓝图合集纳入环境操作记录和蓝图库扫描。
// 使用：市场下载校验后调用。
// 边界：不覆盖原库目录，不启用到游戏。

import (
	env "DysonSphereBox/helper/environment"
	"fmt"
)

// ImportBlueprintPack 职责：按原始子目录导入 ZIP；使用：资源市场导入；边界：失败记录在环境操作中。
func (s *EnvironmentManagerService) ImportBlueprintPack(path, title string) (env.BlueprintPackResult, error) {
	return s.importBlueprintPack(path, title, "")
}

// ImportBlueprintPackToFolder 按指定目录名导入蓝图合集，供市场原地更新复用旧目录名。
// 职责：复用环境操作记录并调用安全合集导入；使用：市场精准替换；边界：不改变公开 ImportBlueprintPack 签名或启用状态。
func (s *EnvironmentManagerService) ImportBlueprintPackToFolder(path, folderName string) (env.BlueprintPackResult, error) {
	return s.importBlueprintPack(path, folderName, folderName)
}

func (s *EnvironmentManagerService) importBlueprintPack(path, title, forcedFolder string) (env.BlueprintPackResult, error) {
	var pack env.BlueprintPackResult
	_, err := s.runRecordedEnvironmentOperation("import", "blueprint", "", map[string]interface{}{"source": "marketPack"}, func() (EnvironmentOperationResult, error) {
		root, err := (env.Resolver{}).LibraryRoot("blueprints")
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		if forcedFolder == "" {
			pack, err = env.ImportBlueprintPack(root, path, title)
		} else {
			pack, err = env.ImportBlueprintPackToFolder(root, path, forcedFolder)
		}
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		page, err := s.ListBlueprints("", "")
		if err != nil {
			return EnvironmentOperationResult{}, err
		}
		return EnvironmentOperationResult{Message: fmt.Sprintf("合集已保存至 %s，其中 %d 个蓝图可解析", pack.FolderName, pack.Count), BlueprintPage: &page}, nil
	})
	return pack, err
}
