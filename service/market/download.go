package market

// 文件职责：编排市场资源复核、下载、导入和导出。
// 使用：市场详情按钮按资源类型调用。
// 边界：下载和导出需验证会话，游戏目录冲突与启用策略沿用环境服务。

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/core"
	envHelper "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
	h "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/system"
	"DysonSphereBox/helper/system/account"
	"DysonSphereBox/service/environment"
)

// ImportResult 职责：交付导入回执；使用：市场展示结果；边界：仅合集有新建目录。
type ImportResult struct {
	// Message 职责：环境操作说明；使用：导入提示；边界：不表示自动启用。
	Message string `json:"message"`
	// Count 职责：导入数；使用：合集提示；边界：单项固定为一。
	Count int `json:"count"`
	// FolderName 职责：实际目录名；使用：完成后定位；边界：仅合集。
	FolderName string `json:"folderName"`
	// FolderPath 职责：本地路径；使用：打开合集；边界：不发送服务器。
	FolderPath string `json:"folderPath"`
	// ShellCode 职责：提供已入库球壳的编码；使用：导入后立即复制；边界：其他类型省略，不记日志。
	ShellCode string `json:"shellCode,omitempty"`
}

type enabledBlueprint struct {
	id  string
	rel string
}

func normalizedBlueprintPath(path string) string {
	return strings.ToLower(filepath.ToSlash(filepath.Clean(path)))
}

func precisionUpdateMessage(operation string, keptEnabled bool) string {
	message := operation + "，已原地更新"
	if keptEnabled {
		message += "，已保持启用状态"
	}
	return message
}

func (s *MarketService) enabledBlueprintsUnder(target string, pack bool) ([]enabledBlueprint, error) {
	root, err := (envHelper.Resolver{}).LibraryRoot("blueprints")
	if err != nil {
		return nil, err
	}
	relTarget, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relTarget) {
		return nil, fmt.Errorf("蓝图更新目标不在蓝图库内")
	}
	var found []enabledBlueprint
	var walk func(string) error
	walk = func(parent string) error {
		manager := environment.EnvironmentManagerService{}
		page, err := manager.ListBlueprints(parent, "")
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			if item.Type == "folder" {
				if err := walk(item.ID); err != nil {
					return err
				}
				continue
			}
			matches := normalizedBlueprintPath(item.RelativePath) == normalizedBlueprintPath(relTarget)
			if pack {
				prefix := normalizedBlueprintPath(relTarget) + "/"
				matches = strings.HasPrefix(normalizedBlueprintPath(item.RelativePath)+"/", prefix)
			}
			if matches && item.State == "enabled" {
				found = append(found, enabledBlueprint{id: item.ID, rel: filepath.Clean(item.RelativePath)})
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return nil, err
	}
	return found, nil
}

// ImportBlueprint 职责：按来源及文件名自动导入蓝图；使用：资源市场；边界：仅 ZIP 进入整合包安全解压流程。
func (s *MarketService) ImportBlueprint(key string, id uint) (ImportResult, error) {
	return s.importResource(key, id, "blueprint")
}

// ImportMecha 职责：导入已校验的机甲皮肤；使用：资源市场；边界：由环境服务确认游戏目录并保护已有文件。
func (s *MarketService) ImportMecha(key string, id uint) (ImportResult, error) {
	return s.importResource(key, id, "mecha")
}

// ImportShell 职责：导入球壳并返回可复制的编码；使用：资源市场；边界：只允许 DYBP 文本，不写入游戏目录。
func (s *MarketService) ImportShell(key string, id uint) (ImportResult, error) {
	return s.importResource(key, id, "shell")
}

// ImportMod 职责：导入社区模组；使用：资源市场和模组页；边界：校验后交由环境服务处理。
func (s *MarketService) ImportMod(key string, id uint) (ImportResult, error) {
	return s.importResource(key, id, "mod")
}

// ImportSave 职责：导入游戏存档；使用：资源市场和模组页；边界：校验后交由环境服务处理。
func (s *MarketService) ImportSave(key string, id uint) (ImportResult, error) {
	return s.importResource(key, id, "save")
}

// acquire 职责：复核登录态详情并取得蓝图码或校验过的文件；使用：导入及另存；边界：按会话键固定服务器与账号，不为内联蓝图调用下载接口。
func (s *MarketService) acquire(key string, id uint, kind string) (api.ResourceDetailDTO, string, *forum.VerifiedDownload, error) {
	if key == "" {
		return api.ResourceDetailDTO{}, "", nil, h.Failure("unauthorized", "请先登录再下载资源")
	}
	r, err := s.GetResourceDetail(key, id)
	if err != nil {
		return r, "", nil, err
	}
	if r.ID != id || r.State != "visible" || (kind != "" && kind != r.ResourceType) || !h.ValidKind(r.ResourceType) {
		return r, "", nil, h.Failure("invalid", "资源类型不匹配或当前不可下载")
	}
	if r.Source == "inline" && (r.ResourceType == "blueprint" || r.ResourceType == "shell") {
		preview, err := s.GetBlueprintPreview(key, id)
		if err != nil {
			return r, "", nil, err
		}
		code, err := h.InlineCode(r.ResourceType, preview.BlueprintCode)
		return r, code, nil, err
	}
	ext := strings.ToLower(filepath.Ext(r.FileName))
	if r.Source != "upload" || !h.ValidExtension(r.ResourceType, ext) {
		return r, "", nil, h.Failure("forbiddenFileType", "不允许下载此文件类型")
	}
	file, err := h.Download(s.ctx(), account.ServerRequests(), key, r, ext)
	if err == nil && r.ResourceType == "shell" {
		code, readErr := envHelper.ReadShellFile(file.FilePath)
		if readErr != nil {
			file.Cleanup()
			return r, "", nil, h.Failure("invalidFile", "球壳文件不是有效的 DYBP: 文本")
		}
		return r, code, file, nil
	}
	return r, "", file, err
}

// importMu 职责：串行化市场选名、落盘和登记；使用：所有市场服务实例；边界：不锁定网络下载与列表查询。
var importMu sync.Mutex

// importResource 职责：按类型调用环境入库操作；使用：资源详情；边界：不安装或启用模组，失败保留原资源。
func (s *MarketService) importResource(key string, id uint, kind string) (ImportResult, error) {
	var result ImportResult
	server := account.CurrentServerBaseURL()
	r, code, file, err := s.acquire(key, id, kind)
	if err != nil {
		return result, err
	}
	defer file.Cleanup()
	importMu.Lock()
	defer importMu.Unlock()
	if server == "" || server != account.CurrentServerBaseURL() {
		return result, h.Failure("stale", "服务器已切换，请重新导入")
	}
	return s.importVerified(server, r, code, file)
}

// importVerified 职责：导入已核验的内容并登记真实目标；使用：市场单次导入；边界：只在环境操作成功后替换对应服务器的记录。
func (s *MarketService) importVerified(server string, r api.ResourceDetailDTO, code string, file *forum.VerifiedDownload) (ImportResult, error) {
	var result ImportResult
	env := environment.EnvironmentManagerService{}
	var previous *h.LocalImportRecord
	if records, syncErr := h.SyncImportRecords(server); syncErr == nil {
		for i := range records {
			if records[i].ResourceID == r.ID && records[i].ResourceType == r.ResourceType {
				previous = &records[i]
				break
			}
		}
	}
	unsafeReplacement := false
	var ownership h.ImportOwnership
	if previous != nil && !previous.MatchesVersion(r.VersionNumber, r.SHA256) {
		var verifyErr error
		ownership, verifyErr = h.VerifyImportOwnership(*previous)
		if verifyErr != nil {
			return result, verifyErr
		}
		unsafeReplacement = len(ownership.Mismatch) > 0
		if len(ownership.Mismatch) == 0 && len(ownership.Existing) > 0 {
			result, _, replaced, replaceErr := s.replaceImportedResource(server, r, code, file, previous, ownership)
			if replaced {
				if replaceErr != nil {
					return result, replaceErr
				}
				if r.ResourceType == "shell" {
					result.ShellCode = code
				}
				return result, nil
			}
		}
	}
	var op environment.EnvironmentOperationResult
	var paths []string
	if r.ResourceType == "blueprint" && file != nil && strings.EqualFold(filepath.Ext(r.FileName), ".zip") {
		pack, err := h.MatchingBlueprintPack(server, r.ResourceSummaryDTO, file)
		if err != nil {
			return result, err
		}
		if pack.FolderPath == "" {
			pack, err = env.ImportBlueprintPack(file.FilePath, r.Title)
			if err != nil {
				return result, err
			}
		}
		paths = []string{pack.FolderPath}
		result = ImportResult{Count: pack.Count, FolderName: pack.FolderName, FolderPath: pack.FolderPath, Message: fmt.Sprintf("已导入 %d 个蓝图至 %s", pack.Count, pack.FolderName)}
		if unsafeReplacement {
			result.Message = "检测到原文件已被手动修改或替换，已保留原文件，新版本已导入为 " + pack.FolderName
		}
	} else {
		plan, err := h.PrepareImport(r.ResourceSummaryDTO, code, file)
		if err != nil {
			return result, err
		}
		paths = plan.TargetPaths
		source := []string{plan.SourcePath}
		switch r.ResourceType {
		case "blueprint":
			if file == nil {
				op, err = env.QuickImportBlueprint("", strings.TrimSuffix(filepath.Base(paths[0]), ".txt"), code)
				break
			}
			data, readErr := os.ReadFile(plan.SourcePath)
			if readErr != nil || !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" || envHelper.ParseBlueprintIconHeader(string(data)).BlueprintKind == "sphere" {
				return result, h.Failure("invalidFile", "蓝图必须为有效 UTF-8 文本")
			}
			op, err = env.ImportBlueprintFiles("", source)
		case "mecha":
			op, err = env.ImportMechas(source)
		case "shell":
			if file == nil {
				op, err = env.QuickImportShell(filepath.Base(paths[0]), code)
			} else {
				op, err = env.ImportShellFiles(source)
			}
		case "mod":
			op, err = env.ImportMod(source)
		case "save":
			op, err = env.ImportSaves(source)
		default:
			return result, h.Failure("invalid", "不支持的资源类型")
		}
		if err != nil {
			return result, err
		}
		result = ImportResult{Message: op.Message, Count: 1}
		if plan.Renamed {
			result.Message += "，已保留原有文件，本次导入为 " + filepath.Base(paths[0])
		}
		if unsafeReplacement {
			result.Message = "检测到原文件已被手动修改或替换，已保留原文件，新版本已导入为 " + filepath.Base(paths[0])
		}
	}
	if r.ResourceType == "shell" {
		result.ShellCode = code
	}
	if err := h.SaveImportRecord(h.LocalImportRecord{ServerURL: server, ResourceID: r.ID, ResourceType: r.ResourceType, Title: r.Title,
		VersionNumber: r.VersionNumber, VersionLabel: r.VersionLabel, SHA256: r.SHA256, FileName: r.FileName, TargetPaths: paths}); err != nil {
		return result, fmt.Errorf("资源已导入，但保存本机导入记录失败：%w", err)
	}
	h.Record("resource.import", r.ID)
	return result, nil
}

// replaceImportedResource 在归属核验通过后原地替换资源，并在失败时恢复旧文件和启用态。
// 职责：编排五类市场资源的精准更新；使用：importVerified 仅在存在旧归属且无冲突时调用；边界：新版来源校验失败或环境操作失败均回滚，不覆盖用户文件。
func (s *MarketService) replaceImportedResource(server string, r api.ResourceDetailDTO, code string, file *forum.VerifiedDownload, previous *h.LocalImportRecord, ownership h.ImportOwnership) (ImportResult, []string, bool, error) {
	var result ImportResult
	var err error
	env := environment.EnvironmentManagerService{}
	snapshot := h.ReplaceSnapshot{}
	oldTarget := ownership.Existing[0]
	wasEnabled := false
	oldModID := ""
	newModID := ""
	var newBlueprintIDs []string
	var oldEnabledBlueprints []enabledBlueprint
	if r.ResourceType == "mod" {
		mods, err := env.ListMods("")
		if err != nil {
			return result, nil, true, err
		}
		root, rootErr := (envHelper.Resolver{}).LibraryRoot("plugins")
		if rootErr != nil {
			return result, nil, true, rootErr
		}
		for _, item := range mods {
			if strings.EqualFold(filepath.Clean(filepath.Join(root, filepath.FromSlash(item.LibraryPath))), filepath.Clean(oldTarget)) {
				wasEnabled, oldModID = item.State == "enabled", item.ID
				break
			}
		}
		if wasEnabled {
			if _, err := env.DisableMod(oldModID); err != nil {
				return result, nil, true, err
			}
		}
	}
	if r.ResourceType == "blueprint" && (file == nil || !strings.EqualFold(filepath.Ext(r.FileName), ".zip")) {
		// 单文件正文在 PrepareImport 前校验，避免移动旧文件后才发现非法输入。
		if file != nil {
			data, err := os.ReadFile(file.FilePath)
			if err != nil || !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" || envHelper.ParseBlueprintIconHeader(string(data)).BlueprintKind == "sphere" {
				return result, nil, true, h.Failure("invalidFile", "蓝图必须为有效 UTF-8 文本")
			}
		}
	}
	isPack := r.ResourceType == "blueprint" && file != nil && strings.EqualFold(filepath.Ext(r.FileName), ".zip")
	oldWasPack := previous != nil && r.ResourceType == "blueprint" && strings.EqualFold(filepath.Ext(previous.FileName), ".zip")
	sameBlueprintShape := r.ResourceType != "blueprint" || isPack == oldWasPack
	if r.ResourceType == "blueprint" {
		oldEnabledBlueprints, err = s.enabledBlueprintsUnder(oldTarget, oldWasPack)
		if err != nil {
			return result, nil, true, err
		}
		for _, item := range oldEnabledBlueprints {
			if _, disableErr := env.DisableBlueprint(item.id); disableErr != nil {
				for _, restored := range oldEnabledBlueprints {
					_, _ = env.EnableBlueprint(restored.id)
				}
				return result, nil, true, disableErr
			}
		}
	}
	restoreStates := func() {
		if wasEnabled && oldModID != "" {
			_, _ = env.EnableMod(oldModID)
		}
		for _, item := range oldEnabledBlueprints {
			_, _ = env.EnableBlueprint(item.id)
		}
	}
	keptEnabled := false
	if isPack {
		if err := envHelper.ValidateBlueprintPack(file.FilePath); err != nil {
			restoreStates()
			return result, nil, true, err
		}
		for _, target := range ownership.Existing {
			if err := snapshot.Stash(target); err != nil {
				_ = snapshot.Restore()
				restoreStates()
				return result, nil, true, err
			}
		}
		var pack envHelper.BlueprintPackResult
		if sameBlueprintShape {
			pack, err = env.ImportBlueprintPackToFolder(file.FilePath, filepath.Base(oldTarget))
		} else {
			pack, err = env.ImportBlueprintPack(file.FilePath, r.Title)
		}
		if err != nil {
			_ = snapshot.Restore()
			for _, item := range oldEnabledBlueprints {
				_, _ = env.EnableBlueprint(item.id)
			}
			return result, nil, true, err
		}
		newBlueprintIDs, err = s.restoreBlueprintEnabledState(env, oldEnabledBlueprints)
		if err != nil {
			for _, id := range newBlueprintIDs {
				_, _ = env.DisableBlueprint(id)
			}
			_ = snapshot.Restore()
			for _, item := range oldEnabledBlueprints {
				_, _ = env.EnableBlueprint(item.id)
			}
			return result, nil, true, err
		}
		keptEnabled = len(oldEnabledBlueprints) > 0
		result = ImportResult{Count: pack.Count, FolderName: pack.FolderName, FolderPath: pack.FolderPath, Message: fmt.Sprintf("已原地更新 %d 个蓝图至 %s", pack.Count, pack.FolderName)}
		if keptEnabled {
			result.Message += "，已保持启用状态"
		}
		if saveErr := h.SaveImportRecord(h.LocalImportRecord{ServerURL: server, ResourceID: r.ID, ResourceType: r.ResourceType, Title: r.Title, VersionNumber: r.VersionNumber, VersionLabel: r.VersionLabel, SHA256: r.SHA256, FileName: r.FileName, TargetPaths: []string{pack.FolderPath}}); saveErr != nil {
			for _, id := range newBlueprintIDs {
				_, _ = env.DisableBlueprint(id)
			}
			_ = snapshot.Restore()
			for _, item := range oldEnabledBlueprints {
				_, _ = env.EnableBlueprint(item.id)
			}
			return result, nil, true, fmt.Errorf("资源已导入，但保存本机导入记录失败：%w", saveErr)
		}
		h.Record("resource.import", r.ID)
		if err := snapshot.Cleanup(); err != nil {
			return result, []string{pack.FolderPath}, true, err
		}
		return result, []string{pack.FolderPath}, true, nil
	}
	plan, err := h.PrepareImport(r.ResourceSummaryDTO, code, file)
	if err != nil {
		restoreStates()
		return result, nil, true, err
	}
	// 先完成来源解压、名称解析和正文校验，再回收旧目标。
	name := filepath.Base(oldTarget)
	if r.ResourceType == "blueprint" && !sameBlueprintShape {
		name = filepath.Base(plan.SourcePath)
	}
	if file != nil && filepath.Base(plan.SourcePath) != name {
		stage, stageErr := os.MkdirTemp(file.TempDir, "replace-")
		if stageErr != nil {
			restoreStates()
			return result, nil, true, stageErr
		}
		aligned := filepath.Join(stage, name)
		if err := os.Rename(plan.SourcePath, aligned); err != nil {
			restoreStates()
			return result, nil, true, err
		}
		plan.SourcePath = aligned
	}
	for _, target := range ownership.Existing {
		if err := snapshot.Stash(target); err != nil {
			_ = snapshot.Restore()
			restoreStates()
			return result, nil, true, err
		}
	}
	origTargets := plan.TargetPaths
	alignedTargets := make([]string, len(origTargets))
	for i, target := range origTargets {
		alignedTargets[i] = filepath.Join(filepath.Dir(target), name)
	}
	plan.TargetPaths = alignedTargets
	var op environment.EnvironmentOperationResult
	sources := []string{plan.SourcePath}
	switch r.ResourceType {
	case "blueprint":
		if file == nil {
			op, err = env.QuickImportBlueprint("", strings.TrimSuffix(name, filepath.Ext(name)), code)
		} else {
			op, err = env.ImportBlueprintFiles("", sources)
		}
	case "mod":
		op, err = env.ImportMod(sources)
	case "mecha":
		op, err = env.ImportMechas(sources)
	case "shell":
		if file == nil {
			op, err = env.QuickImportShell(name, code)
		} else {
			op, err = env.ImportShellFiles(sources)
		}
	case "save":
		op, err = env.ImportSaves(sources)
	default:
		_ = snapshot.Restore()
		restoreStates()
		return result, nil, true, h.Failure("invalid", "不支持的资源类型")
	}
	if err != nil {
		_ = snapshot.Restore()
		restoreStates()
		return result, nil, true, err
	}
	if r.ResourceType == "blueprint" {
		newBlueprintIDs, err = s.restoreBlueprintEnabledState(env, oldEnabledBlueprints)
		if err != nil {
			for _, id := range newBlueprintIDs {
				_, _ = env.DisableBlueprint(id)
			}
			_ = snapshot.Restore()
			for _, item := range oldEnabledBlueprints {
				_, _ = env.EnableBlueprint(item.id)
			}
			return result, nil, true, err
		}
		keptEnabled = len(newBlueprintIDs) > 0
	}
	if wasEnabled && r.ResourceType == "mod" {
		mods, listErr := env.ListMods("")
		if listErr == nil {
			root, rootErr := (envHelper.Resolver{}).LibraryRoot("plugins")
			if rootErr == nil {
				for _, item := range mods {
					if strings.EqualFold(filepath.Clean(filepath.Join(root, filepath.FromSlash(item.LibraryPath))), filepath.Clean(plan.TargetPaths[0])) {
						if _, enableErr := env.EnableMod(item.ID); enableErr != nil {
							_ = snapshot.Restore()
							restoreStates()
							return result, nil, true, enableErr
						}
						newModID = item.ID
						keptEnabled = true
						break
					}
				}
			}
		}
	}
	if saveErr := h.SaveImportRecord(h.LocalImportRecord{ServerURL: server, ResourceID: r.ID, ResourceType: r.ResourceType, Title: r.Title, VersionNumber: r.VersionNumber, VersionLabel: r.VersionLabel, SHA256: r.SHA256, FileName: r.FileName, TargetPaths: plan.TargetPaths}); saveErr != nil {
		if newModID != "" {
			_, _ = env.DisableMod(newModID)
		}
		for _, id := range newBlueprintIDs {
			_, _ = env.DisableBlueprint(id)
		}
		_ = snapshot.Restore()
		if wasEnabled && oldModID != "" {
			_, _ = env.EnableMod(oldModID)
		}
		for _, item := range oldEnabledBlueprints {
			_, _ = env.EnableBlueprint(item.id)
		}
		return result, nil, true, fmt.Errorf("资源已导入，但保存本机导入记录失败：%w", saveErr)
	}
	h.Record("resource.import", r.ID)
	if err := snapshot.Cleanup(); err != nil {
		return result, plan.TargetPaths, true, err
	}
	result = ImportResult{Message: precisionUpdateMessage(op.Message, keptEnabled), Count: 1}
	return result, plan.TargetPaths, true, nil
}

func (s *MarketService) restoreBlueprintEnabledState(env environment.EnvironmentManagerService, old []enabledBlueprint) ([]string, error) {
	if len(old) == 0 {
		return nil, nil
	}
	page, err := env.ListBlueprints("", "")
	if err != nil {
		return nil, err
	}
	items := make(map[string]string)
	var walk func(environment.EnvironmentBlueprintPage) error
	walk = func(current environment.EnvironmentBlueprintPage) error {
		for _, item := range current.Items {
			if item.Type == "folder" {
				next, err := env.ListBlueprints(item.ID, "")
				if err != nil {
					return err
				}
				if err := walk(next); err != nil {
					return err
				}
				continue
			}
			items[normalizedBlueprintPath(item.RelativePath)] = item.ID
		}
		return nil
	}
	if err := walk(page); err != nil {
		return nil, err
	}
	var enabledIDs []string
	for _, previous := range old {
		if id := items[normalizedBlueprintPath(previous.rel)]; id != "" {
			if _, err := env.EnableBlueprint(id); err != nil {
				return enabledIDs, err
			}
			enabledIDs = append(enabledIDs, id)
		}
	}
	return enabledIDs, nil
}

// saveDialog 职责：请求用户确定本地保存位置；使用：分享卡片和资源；边界：取消返回空串。
func (s *MarketService) saveDialog(name, ext string) (string, error) {
	if core.GLOBAL.RuntimeContext == nil {
		return "", h.Failure("unavailable", "桌面尚未就绪")
	}
	dialog := system.FileDialog{Title: "保存资源市场文件", FileType: "资源文件", Pattern: "*" + ext}
	return dialog.Save(s.ctx(), forum.SanitizeDownloadFilename(name, "market", ext))
}

// SaveResourceFile 职责：将内联蓝图、球壳或已校验的文件另存；使用：登录用户；边界：取消保存仍清理下载临时目录。
func (s *MarketService) SaveResourceFile(key string, id uint) (string, error) {
	r, code, file, err := s.acquire(key, id, "")
	if err != nil {
		return "", err
	}
	defer file.Cleanup()
	var reader io.Reader = strings.NewReader(code)
	name, ext := r.Title, ".txt"
	if file != nil {
		name, ext = r.FileName, filepath.Ext(r.FileName)
		src, err := os.Open(file.FilePath)
		if err != nil {
			return "", err
		}
		defer src.Close()
		reader = src
	}
	target, err := s.saveDialog(name, ext)
	if err != nil || target == "" {
		return "", err
	}
	if _, err = account.ServerRequests().Capture(api.DownloadAPI, key); err != nil {
		return "", h.Failure("stale", "账号已切换")
	}
	if err = h.SaveFile(target, ext, reader); err != nil {
		return "", err
	}
	h.Record("save", id)
	return target, nil
}

// SaveShareCardImage 职责：保存本地 PNG 分享卡；使用：市场分享弹窗；边界：复用论坛魔数、体积和原子写入校验。
func (s *MarketService) SaveShareCardImage(name, pngBase64 string) (string, error) {
	raw, err := forum.DecodeShareCardPNG(pngBase64)
	if err != nil {
		return "", err
	}
	target, err := s.saveDialog(name, ".png")
	if err != nil || target == "" {
		return "", err
	}
	if err = forum.WriteShareCardPNG(target, raw); err != nil {
		return "", err
	}
	h.Record("saveCard", 0)
	return target, nil
}
