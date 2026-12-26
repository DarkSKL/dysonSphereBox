package blueprintlib

// 文件职责：定位蓝图镜像并转换迁移路径及索引记录。
// 使用：服务层在每次读写前调用，确认后仍复扫。
// 边界：不修改镜像或游戏文件，不决定是否启用或写入数据库。

import (
	"fmt"
	"path/filepath"
	"strings"

	env "DysonSphereBox/helper/environment"
	envpath "DysonSphereBox/helper/environment/pathops"
	environmentModel "DysonSphereBox/model/environment"
)

// Scan 职责：解析客户端蓝图库并读取当前节点；使用：列表和写入前复核。
// 边界：每次调用均重新扫描，不能以旧的页面数据授权文件操作。
func Scan() (string, []env.BlueprintResource, error) {
	root, err := (env.Resolver{}).LibraryRoot("blueprints")
	if err != nil {
		return "", nil, err
	}
	nodes, err := env.ScanBlueprints(root)
	return root, nodes, err
}

// FindNode 职责：按扫描顺序查找单个节点；使用：详情、导出、启用或目标目录复核。
// 边界：kind 为空时不限类型，指定类型时取同时满足 ID 和类型的首项；多次查询应使用 Tree。
func FindNode(nodes []env.BlueprintResource, id, kind string) (env.BlueprintResource, bool) {
	for _, node := range nodes {
		if node.ID == id && (kind == "" || node.Type == kind) {
			return node, true
		}
	}
	return env.BlueprintResource{}, false
}

// Lookup 职责：定位一个客户端镜像节点；使用：按 ID 查询详情、改名、查找父级及记录迁移前的回滚路径。
// 边界：按扫描顺序取首个匹配项，找不到时返回空节点和原有错误。
func Lookup(id string) (string, env.BlueprintResource, error) {
	root, nodes, err := Scan()
	if err != nil {
		return "", env.BlueprintResource{}, err
	}
	if node, ok := FindNode(nodes, id, ""); ok {
		return root, node, nil
	}
	return "", env.BlueprintResource{}, fmt.Errorf("未找到蓝图资源")
}

// FolderPath 职责：将目标目录 ID 还原为客户端镜像相对路径；使用：新建、导入、移动前复核。
// 边界：空白 ID 表示根目录，其余 ID 必须匹配扫描到的文件夹。
func FolderPath(id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", nil
	}
	_, nodes, err := Scan()
	if err != nil {
		return "", err
	}
	if node, ok := FindNode(nodes, id, "folder"); ok {
		return node.RelativePath, nil
	}
	return "", fmt.Errorf("未找到蓝图文件夹")
}

// RenamedPath 职责：根据原节点计算改名后的路径；使用：预览和实际改名使用相同的名称规则。
// 边界：只为文件追加扫描记录的扩展名，不检查目标是否占用或执行写入。
func RenamedPath(node env.BlueprintResource, oldPath, name string) (string, error) {
	safeName, err := envpath.WindowsName(name)
	if err != nil {
		return "", err
	}
	if node.Type == "blueprint" {
		safeName += node.Extension
	}
	return filepath.Join(filepath.Dir(oldPath), safeName), nil
}

// MigrationBase 计算蓝图迁移后的根相对路径。
// 职责：按 move 或 rename 参数推导被操作节点的新相对路径。
// 使用：PreviewBlueprintMigration 调用。
// 边界：只计算路径，不移动文件；非法名称和循环移动返回错误。
func (tree Tree) MigrationBase(selected env.BlueprintResource, operation string, targetParentId string, targetName string) (string, error) {
	switch operation {
	case "move":
		if selected.Type == "folder" && tree.Contains(selected.ID, targetParentId) {
			return "", fmt.Errorf("不能把文件夹移动到自身或子文件夹中")
		}
		targetParentPath, err := FolderPath(targetParentId)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(filepath.Clean(filepath.Join(filepath.FromSlash(targetParentPath), filepath.Base(filepath.FromSlash(selected.RelativePath))))), nil
	case "rename":
		path, err := RenamedPath(selected, filepath.FromSlash(selected.RelativePath), targetName)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(filepath.Clean(path)), nil
	default:
		return "", fmt.Errorf("不支持的蓝图迁移预览操作: %s", operation)
	}
}

// RemapRelativePath 将迁移前子路径映射到迁移后子路径。
// 职责：保留文件夹迁移时的子树相对层级，单文件迁移直接返回新文件路径。
// 使用：PreviewBlueprintMigration 构造新目标路径。
// 边界：输入路径均为 slash 格式；无法求相对路径时回退新根路径。
func RemapRelativePath(selected env.BlueprintResource, oldRelativePath string, newBaseRelativePath string) string {
	if selected.Type == "blueprint" {
		return filepath.ToSlash(filepath.Clean(newBaseRelativePath))
	}
	childRelativePath, err := filepath.Rel(filepath.FromSlash(selected.RelativePath), filepath.FromSlash(oldRelativePath))
	if err != nil {
		return filepath.ToSlash(filepath.Clean(newBaseRelativePath))
	}
	return filepath.ToSlash(filepath.Clean(filepath.Join(filepath.FromSlash(newBaseRelativePath), childRelativePath)))
}

// ItemRecord 将蓝图扫描结果转换为持久化资源。
// 职责：统一蓝图资源 ID、父节点、状态和相对目录。
// 使用：EnableBlueprint 和首次纳管流程保存 EnvItem 前调用。
// 边界：文件夹资源不应调用该转换函数作为启用资源。
func ItemRecord(resource env.BlueprintResource, state string, sourceType string) environmentModel.EnvItem {
	relativeDir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(resource.RelativePath)))
	if relativeDir == "." {
		relativeDir = ""
	}
	return environmentModel.EnvItem{
		ID:                   resource.ID,
		Kind:                 "blueprint",
		Name:                 resource.Name,
		ParentID:             resource.ParentID,
		State:                state,
		SourceType:           sourceType,
		LibraryPath:          filepath.ToSlash(filepath.Join("blueprints", filepath.FromSlash(resource.RelativePath))),
		BlueprintRelativeDir: relativeDir,
		SizeBytes:            resource.SizeBytes,
	}
}
