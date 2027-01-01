package seed

// 文件职责：协调地图种子文件对话框。使用：页面导入导出按钮调用。边界：路径由原生对话框给出，取消不产生副作用。

import (
	"DysonSphereBox/core"
	"DysonSphereBox/helper/seed/audit"
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/exchange"
	"DysonSphereBox/helper/seed/store"
	"errors"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// dialogReady 职责：检查原生界面可用性。使用：文件对话框前调用。边界：避免无上下文调用运行时。
func (s *Service) dialogReady() error {
	ctx := core.GLOBAL.RuntimeContext
	if ctx == nil || ctx.Value("frontend") == nil || ctx.Err() != nil {
		return errors.New("请在桌面应用中使用文件对话框")
	}
	return nil
}

// ImportRuleFileDialog 职责：选择并读取规则文件。使用：规则编辑器调用。边界：关闭对话框返回取消标志。
func (s *Service) ImportRuleFileDialog(mode string) (res contract.RuleImportResponse) {
	err := s.dialogReady()
	if err == nil {
		var path string
		path, err = runtime.OpenFileDialog(core.GLOBAL.RuntimeContext, runtime.OpenDialogOptions{Title: "导入种子规则", Filters: []runtime.FileFilter{{DisplayName: "规则文件", Pattern: "*.json"}}})
		if err == nil && path == "" {
			res.Data.Canceled = true
		} else if err == nil {
			var data []byte
			data, err = exchange.ReadRuleFile(path)
			if err == nil {
				res.Data, err = exchange.ImportRule(data, mode)
			}
		}
	}
	res.Status = audit.Status(err)
	return
}

// saveDialog 职责：请求导出目标。使用：所有文本导出共用。边界：不允许页面直接传入路径。
func (s *Service) saveDialog(name, pattern string) (string, error) {
	if err := s.dialogReady(); err != nil {
		return "", err
	}
	return runtime.SaveFileDialog(core.GLOBAL.RuntimeContext, runtime.SaveDialogOptions{Title: "导出地图种子数据", DefaultFilename: name, Filters: []runtime.FileFilter{{DisplayName: "导出文件", Pattern: pattern}}})
}

// ExportRuleFileDialog 职责：导出兼容规则文件。使用：页面规则面板调用。边界：先校验草稿再选择文件。
func (s *Service) ExportRuleFileDialog(req contract.RuleExportRequest) (res contract.ExportFileResponse) {
	data, err := exchange.ExportRule(req)
	if err == nil {
		path, e := s.saveDialog("seed-rules-"+req.Mode+".json", "*.json")
		err = e
		if err == nil && path == "" {
			res.Data.Canceled = true
		} else if err == nil {
			err = exchange.WriteRuleFile(path, data)
			if err == nil {
				res.Data.Path = path
				res.Data.Count = 1
			}
		}
	}
	res.Status = audit.RecordFailure("exportRule", err)
	return
}

// ImportSeedListFileDialog 职责：选择并缓存种子列表。使用：扫描范围编辑器调用。边界：最多暂存四份，只回传凭据及摘要。
func (s *Service) ImportSeedListFileDialog() (res contract.SeedListImportResponse) {
	err := s.dialogReady()
	if err == nil {
		var paths []string
		paths, err = runtime.OpenMultipleFilesDialog(core.GLOBAL.RuntimeContext, runtime.OpenDialogOptions{Title: "导入种子表", Filters: []runtime.FileFilter{{DisplayName: "种子表", Pattern: "*.txt;*.csv;*.tsv"}}})
		if err == nil && len(paths) == 0 {
			res.Data.Canceled = true
		} else if err == nil {
			var values []int32
			values, err = exchange.ReadSeeds(paths)
			if err == nil {
				token := uuid.NewString()
				s.lists.put(token, values, 4)
				res.Data = contract.SeedListImport{Token: token, Count: len(values), Start: values[0], End: values[len(values)-1]}
			}
		}
	}
	res.Status = audit.Status(err)
	return
}

// exportSeeds 职责：流式写出种子。使用：由列表或命中导出调用。边界：写入失败时保留原文件。
func (s *Service) exportSeeds(name string, stream func(func(int32) error) error) (res contract.ExportFileResponse) {
	path, err := s.saveDialog(name, "*.txt")
	if err == nil && path == "" {
		res.Data.Canceled = true
	} else if err == nil {
		res.Data.Count, err = exchange.WriteSeeds(path, stream)
		if err == nil {
			res.Data.Path = path
		}
	}
	res.Status = audit.RecordFailure("exportSeeds", err)
	return
}

// ExportSeedListFileDialog 职责：导出暂存或已保存的有序列表。使用：扫描范围编辑器调用。边界：不返回完整种子数组。
func (s *Service) ExportSeedListFileDialog(req contract.SeedListExportRequest) contract.ExportFileResponse {
	values, err := s.listValues(req.SeedListToken, req.ProfileID)
	if err != nil {
		return contract.ExportFileResponse{Status: audit.Status(err)}
	}
	return s.exportSeeds("seed-list.txt", func(write func(int32) error) error {
		for _, k := range values {
			if err := write(k); err != nil {
				return err
			}
		}
		return nil
	})
}

// ExportHitsFileDialog 职责：导出全部已确认命中。使用：底部结果带调用。边界：取消不生成文件。
func (s *Service) ExportHitsFileDialog(profileID string) contract.ExportFileResponse {
	return s.exportSeeds("matched-seeds.txt", func(write func(int32) error) error { return store.StreamHits(profileID, write) })
}
