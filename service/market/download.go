package market

// 文件职责：编排市场资源复核、下载、导入和导出。
// 使用：市场详情按钮按资源类型调用。
// 边界：下载和导出需验证会话，游戏目录冲突与启用策略沿用环境服务。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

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

// acquire 职责：读取最新登录态详情并取得同版正文或校验过的文件；使用：导入及另存；边界：内联资源不调用下载接口。
func (s *MarketService) acquire(key string, id uint, kind string) (api.ResourceDetailDTO, string, *forum.VerifiedDownload, error) {
	if key == "" {
		return api.ResourceDetailDTO{}, "", nil, h.Failure("unauthorized", "请先登录再下载资源")
	}
	r, err := s.RefreshResourceDetail(key, id)
	if err != nil {
		return r, "", nil, err
	}
	if r.ID != id || r.State != "visible" || (kind != "" && kind != r.ResourceType) || !h.ValidKind(r.ResourceType) {
		return r, "", nil, h.Failure("invalid", "资源类型不匹配或当前不可下载")
	}
	if r.Source == "inline" && (r.ResourceType == "blueprint" || r.ResourceType == "shell") {
		preview, err := h.ReadResourcePreview(s.ctx(), key, r)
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

// importResource 职责：按类型调用环境入库操作；使用：资源详情；边界：等待写入窗口后重新核对原会话。
func (s *MarketService) importResource(key string, id uint, kind string) (ImportResult, error) {
	var result ImportResult
	r, code, file, err := s.acquire(key, id, kind)
	if err != nil {
		return result, err
	}
	defer file.Cleanup()
	importMu.Lock()
	defer importMu.Unlock()
	session, err := account.ServerRequests().Capture(api.DownloadAPI, key)
	if err != nil || session.Current() != nil {
		return result, h.Failure("stale", "账号或服务器已切换，请重新导入")
	}
	server := session.Transport.(*core.HTTPClient).BaseURL()
	if r.ResourceType == "mod" {
		ctx, cancel := context.WithCancel(s.ctx())
		defer cancel()
		stop := context.AfterFunc(session.Scope.Context, cancel)
		defer stop()
		if session.Scope.Context.Err() != nil {
			return result, h.Failure("stale", "账号或服务器已切换，请重新导入")
		}
		return s.importVerifiedMod(ctx, server, r.ResourceSummaryDTO, file)
	}
	return s.importVerified(server, r, code, file)
}

// importVerified 职责：将已校验的蓝图、机甲、球壳或存档交给本机导入事务。使用：网络校验及会话复核完成后。
// 边界：这些资源沿用市场索引导入流程。
func (s *MarketService) importVerified(server string, r api.ResourceDetailDTO, code string, file *forum.VerifiedDownload) (ImportResult, error) {
	var result ImportResult
	run := func(env environment.EnvironmentManagerService) error {
		return h.WithImportIndex(server, r.ID, func(index *h.ImportIndex) error {
			state := importState{env: &env}
			plan, err := index.PrepareImport(r.ResourceSummaryDTO, code, file)
			if err != nil {
				return err
			}
			result, err = state.apply(index, plan)
			return err
		})
	}
	var err error
	switch r.ResourceType {
	case "mecha", "shell":
		err = envHelper.WithManagedAssetWriteLock(func() error {
			return run(environment.EnvironmentManagerService{})
		})
	default:
		err = run(environment.EnvironmentManagerService{})
	}
	return result, err
}

// apply 职责：统一首次入库、冲突另存及原地更新的提交顺序。使用：在市场索引和必要的模组锁内执行。
// 边界：同版复用仅刷新变化的展示信息，不重写资源文件；索引失败不能留下未登记的新文件，已提交记录不再回滚。
// 逻辑流：复核预选路径 => 暂停已启用项 => 暂存旧版并写入 => 按原路径恢复启用 => 提交索引 => 清理备份。
func (state *importState) apply(index *h.ImportIndex, plan h.ImportPlan) (result ImportResult, err error) {
	if plan.Reused {
		if err := index.RefreshDisplayMeta(plan); err != nil {
			return result, fmt.Errorf("更新本机导入展示信息失败：%w", err)
		}
		return state.receipt(plan, "本机已有完整的相同版本，已复用"), nil
	}
	if err := plan.CheckTargets(); err != nil {
		return result, err
	}
	if err := index.PrepareWrite(); err != nil {
		return result, err
	}
	var snapshot h.ReplaceSnapshot
	var operationID uint
	committed := false
	defer func() {
		if !committed {
			finishFailed := operationID != 0 && environment.FailedOperationFinishID(err) == operationID
			restoreErr := state.rollback(&snapshot, plan.Previous)
			if restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("导入回滚未完成：%w", restoreErr))
			}
			if operationID != 0 && err != nil {
				if logErr := environment.RecordMarketImportRollback(state.env, operationID, err, restoreErr); logErr != nil {
					err = errors.Join(err, fmt.Errorf("记录市场回滚结果失败：%w", logErr))
				}
			}
			if finishFailed {
				err = &importFinishFailure{cause: err, restore: restoreErr}
			}
		}
	}()
	if err := state.suspend(plan.Previous); err != nil {
		return result, err
	}
	if err := snapshot.Stage(plan); err != nil {
		return result, err
	}
	op, err := state.write(plan, &snapshot)
	operationID = op.OperationID
	if err != nil {
		return result, err
	}
	if len(state.oldBlueprints) > 0 {
		if err := snapshot.CheckPublished(); err != nil {
			return result, err
		}
		if err := state.resume(plan.TargetPaths[0]); err != nil {
			return result, err
		}
	}
	committed, err = index.Commit(plan, &snapshot, func(publish func() error) error {
		return environment.IndexMarketImport(state.env, plan.ResourceType, plan.TargetPaths[0], op, publish)
	})
	if err != nil {
		return result, fmt.Errorf("保存本机导入记录失败：%w", err)
	}
	result = state.receipt(plan, op.Message)
	h.Record("resource.import", plan.ResourceID)
	if err := snapshot.Cleanup(); err != nil {
		return result, fmt.Errorf("资源已导入，旧版备份清理失败：%w", err)
	}
	return result, nil
}

// write 职责：排他发布已校验的来源并记录环境操作。使用：原件暂存成功后执行。
// 边界：写入凭据来自暂存源；环境服务只复核发布结果，不接管同名目标。
func (state *importState) write(plan h.ImportPlan, snapshot *h.ReplaceSnapshot) (environment.EnvironmentOperationResult, error) {
	message := ""
	inline := plan.SourcePath == ""
	switch plan.ResourceType {
	case "blueprint":
		switch {
		case plan.TreeSHA256 != "":
			message = fmt.Sprintf("已导入 %d 个蓝图至 %s", plan.Count, filepath.Base(plan.TargetPaths[0]))
		case inline:
			message = "蓝图已快速导入"
		case plan.Count == 0:
			message = "已保存 1 个文本说明"
		default:
			message = "已导入 1 个蓝图文件"
		}
	case "mecha":
		message = "已导入 1 个机甲皮肤"
	case "shell":
		message = "已导入 1 个球壳"
		if inline {
			message = "球壳已存入本机球壳库"
		}
	case "save":
		message = "已导入 1 个存档"
	default:
		return environment.EnvironmentOperationResult{}, h.Failure("invalid", "不支持的资源类型")
	}
	return environment.RecordMarketImport(state.env, plan.ResourceType, inline, message, func() error {
		return snapshot.Publish(plan)
	})
}

// receipt 职责：按实际目标与启用结果生成回执。使用：复用或成功提交后。边界：不把未匹配的旧蓝图算作已恢复。
func (state *importState) receipt(plan h.ImportPlan, message string) ImportResult {
	target := plan.TargetPaths[0]
	result := ImportResult{Count: plan.Count, Message: message}
	if plan.ResourceType == "shell" {
		result.ShellCode = plan.Code
	}
	if plan.ResourceType == "blueprint" && plan.TreeSHA256 != "" {
		result.FolderName, result.FolderPath = filepath.Base(target), target
	}
	switch {
	case plan.RepairPath != "":
		result.Message = "已补齐缺失的机甲副本，原有副本未改动"
	case plan.Previous != nil:
		if strings.EqualFold(plan.Previous.TargetPaths[0], target) {
			result.Message += "，已原地更新"
		} else {
			result.Message += "，已更新为 " + filepath.Base(target)
		}
	case plan.Preserved || plan.Renamed:
		result.Message += "，已保留原有文件，本次导入为 " + filepath.Base(target)
	}
	if len(state.oldBlueprints) > 0 {
		result.Message += fmt.Sprintf("，已恢复 %d/%d 个蓝图的启用状态", len(state.newBlueprints), len(state.oldBlueprints))
	}
	return result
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
