package environment

// 文件职责：查询客户端蓝图库的目录页与详情。
// 使用：环境页、论坛选择器和工厂工具读取本地蓝图。
// 边界：不修改文件或数据库，详情保留预览裁剪规则。

import (
	"fmt"
	"path/filepath"
	"strings"

	environmentHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/environment/blueprintlib"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/sphereblueprint"
)

// ListBlueprints 返回客户端蓝图目录页。
// 职责：扫描 AppData/blueprints 镜像目录并返回指定父节点下的节点。
// 使用：环境页蓝图标签进入文件夹、搜索和刷新时调用。
// 边界：目录树来自本次文件系统扫描，不执行数据库移动或重命名。
// @MCP:tool
// @MCP:name list_blueprints
// @MCP:group blueprint
// @MCP:description 查询本地蓝图与文件夹列表
// @MCP:displayName 查询蓝图列表
// @MCP:prompt 适用场景：当用户需要「查询蓝图列表」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolListBlueprints
// @MCP:param parentId {"default":"","maxLength":120,"type":"string"}
// @MCP:param query {"default":"","maxLength":100,"type":"string"}
func (service *EnvironmentManagerService) ListBlueprints(parentId string, query string) (EnvironmentBlueprintPage, error) {
	libraryRoot, resources, err := blueprintlib.Scan()
	if err != nil {
		return EnvironmentBlueprintPage{}, err
	}
	states, err := service.loadItemStates("blueprint")
	if err != nil {
		return EnvironmentBlueprintPage{}, err
	}

	query = strings.ToLower(strings.TrimSpace(query))
	tree := blueprintlib.Index(resources)
	totalBlueprints := 0
	enabledBlueprints := 0
	totalFolders := 0
	for _, resource := range resources {
		if resource.Type == "folder" {
			totalFolders++
			continue
		}
		totalBlueprints++
		if states[resource.ID] == environmentHelper.EnvironmentStateEnabled {
			enabledBlueprints++
		}
	}

	items := make([]EnvironmentBlueprintItem, 0)
	for _, resource := range resources {
		if resource.ParentID != parentId {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(resource.Name), query) {
			continue
		}
		if state := states[resource.ID]; state != "" && resource.Type == "blueprint" {
			resource.State = state
		}
		var header environmentHelper.BlueprintIconHeader
		if resource.Type == "blueprint" {
			blueprintPath := filepath.Join(libraryRoot, filepath.FromSlash(resource.RelativePath))
			header = environmentHelper.ReadBlueprintIconHeader(blueprintPath)
		}
		items = append(items, service.blueprintItem(resource, header, tree.ChildCount(resource.ID)))
	}

	trail := tree.Breadcrumbs(parentId)
	breadcrumbs := make([]EnvironmentBlueprintBreadcrumb, 0, len(trail))
	for _, folder := range trail {
		breadcrumbs = append(breadcrumbs, EnvironmentBlueprintBreadcrumb{ID: folder.ID, Name: folder.Name})
	}
	return EnvironmentBlueprintPage{
		ParentID:          parentId,
		Breadcrumbs:       breadcrumbs,
		Items:             items,
		TotalBlueprints:   totalBlueprints,
		EnabledBlueprints: enabledBlueprints,
		TotalFolders:      totalFolders,
	}, nil
}

// GetBlueprintDetail 返回客户端蓝图文件详情。
// 职责：按蓝图 ID 定位 AppData/blueprints 中的单个蓝图文件，自动识别地面工厂蓝图（BLUEPRINT）与戴森球蓝图（DYBP）并解析为详情数据。
// 使用：环境页蓝图卡片右键“查看详情”打开 Drawer、量化生成器打开蓝图以及论坛选择托管蓝图时调用。
// 边界：只读客户端镜像文件；不修改磁盘文件；为避免数万建筑蓝图阻塞 Wails IPC，返回前清空 Parsed.Binary.Buildings 仅保留统计与区域。
// 逻辑流：1. 扫描资源库定位蓝图并校验越界 => 2. 读取文本并去 BOM => 3. 按 DYBP/BLUEPRINT 分流解析并生成预览兼容编码 => 4. 裁剪建筑明细分发给前端。
// @MCP:tool
// @MCP:name get_blueprint_detail
// @MCP:group blueprint
// @MCP:description 查询本地蓝图文件的详情摘要（类型、蓝图类别、区域/建筑统计与元信息），不返回完整蓝图编码；文件夹不支持详情
// @MCP:displayName 查询蓝图详情
// @MCP:prompt 适用场景：当用户需要「查询蓝图详情」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetBlueprintDetail
// @MCP:param itemId {"maxLength":200,"minLength":1,"type":"string"}
// @MCP:required itemId
func (service *EnvironmentManagerService) GetBlueprintDetail(itemId string) (EnvironmentBlueprintDetail, error) {
	libraryRoot, resource, err := blueprintlib.Lookup(itemId)
	if err != nil {
		return EnvironmentBlueprintDetail{}, err
	}
	if resource.Type != "blueprint" {
		return EnvironmentBlueprintDetail{}, fmt.Errorf("只能查看蓝图文件详情")
	}

	blueprintPath := filepath.Join(libraryRoot, filepath.FromSlash(resource.RelativePath))
	if !fileops.IsSubPath(libraryRoot, blueprintPath) {
		return EnvironmentBlueprintDetail{}, fmt.Errorf("蓝图路径越界")
	}
	content, err := environmentHelper.ReadBlueprintTextFile(blueprintPath)
	if err != nil {
		return EnvironmentBlueprintDetail{}, fmt.Errorf("读取蓝图文件失败: %w", err)
	}
	blueprintCode := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(content), "\uFEFF"))
	header := environmentHelper.ParseBlueprintIconHeader(blueprintCode)
	libraryPath := filepath.ToSlash(filepath.Join("blueprints", filepath.FromSlash(resource.RelativePath)))
	item := service.blueprintItem(resource, header, 0)

	if environmentHelper.IsDysonSphereBlueprintCode(blueprintCode) {
		sphereModel, parseErr := sphereblueprint.Parse(blueprintCode)
		if parseErr != nil {
			return EnvironmentBlueprintDetail{}, parseErr
		}
		return EnvironmentBlueprintDetail{
			Kind:        "sphere",
			Item:        item,
			LibraryPath: libraryPath,
			Code:        blueprintCode,
			Sphere:      sphereModel,
		}, nil
	}

	parsed, previewCode, err := environmentHelper.ParseBlueprintCodeForPreview(blueprintCode)
	if err != nil {
		return EnvironmentBlueprintDetail{}, err
	}
	// 前端详情抽屉和论坛选择器只消费 summary / meta / areas / dragBoxSize，不遍历逐个建筑；
	// 释放建筑明细切片避免数万建筑蓝图触发数十 MB JSON 序列化卡顿或 IPC 失败。
	parsed.Binary.Buildings = []environmentHelper.BlueprintBuilding{}

	return EnvironmentBlueprintDetail{
		Kind:        "factory",
		Item:        item,
		LibraryPath: libraryPath,
		Code:        blueprintCode,
		PreviewCode: previewCode,
		Parsed:      parsed,
	}, nil
}

// blueprintItem 职责：统一目录页和详情页的蓝图条目映射；使用：读取图标头并按入口填入状态后调用。
// 边界：详情页子项数为零，不在映射时读取文件或更改状态。
func (*EnvironmentManagerService) blueprintItem(resource environmentHelper.BlueprintResource, header environmentHelper.BlueprintIconHeader, count int) EnvironmentBlueprintItem {
	return EnvironmentBlueprintItem{
		ID:            resource.ID,
		ParentID:      resource.ParentID,
		Type:          resource.Type,
		Name:          resource.Name,
		State:         resource.State,
		SizeBytes:     resource.SizeBytes,
		UpdatedAt:     resource.UpdatedAt,
		RelativePath:  resource.RelativePath,
		Extension:     resource.Extension,
		ChildCount:    count,
		BlueprintKind: header.BlueprintKind,
		IconLayout:    header.IconLayout,
		Icons:         header.Icons,
	}
}
