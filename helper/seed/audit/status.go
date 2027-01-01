package audit

// 文件职责：统一地图种子错误信封与审计。使用：由服务层决定是否记录失败。边界：不写入规则内容或种子表。

import (
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/engine"
	systemHelper "DysonSphereBox/helper/system"
	"context"
	"errors"
	"gorm.io/gorm"
	"os"
	"strings"
)

// Status 职责：转换后端错误为中文提示。使用：所有桌面响应共用。边界：保留原始技术详情。
func Status(err error) contract.Status {
	if err == nil {
		return contract.Status{Code: "OK"}
	}
	s := contract.Status{Code: "INVALID_INPUT", Message: err.Error(), Suggestion: "请检查输入或重新加载档案", Detail: err.Error()}
	var validation *engine.ValidationError
	var path *os.PathError
	switch {
	case errors.As(err, &validation):
		s.Code = validation.Code
		s.Message = "请检查种子参数或规则中的 " + validation.Stage
		s.Suggestion = "请检查数值范围、选项和条件组"
	case errors.Is(err, context.Canceled):
		s.Code = "CANCELED"
		s.Message = "种子任务已取消"
		s.Suggestion = "需要时可重新开始"
	case errors.As(err, &path):
		s.Code = "FILE_ERROR"
		s.Message = "文件读写失败"
		s.Suggestion = "请确认文件可访问并检查目标目录权限"
	case errors.Is(err, gorm.ErrRecordNotFound):
		s.Code = "NOT_FOUND"
		s.Message = "未找到本地搜索档案或列表"
	case errors.Is(err, gorm.ErrInvalidDB) || strings.Contains(strings.ToLower(err.Error()), "sqlite") || strings.Contains(err.Error(), "database") || strings.Contains(err.Error(), "数据库") || strings.Contains(err.Error(), "constraint"):
		s.Code = "DATABASE_ERROR"
		s.Message = "本地档案读写失败"
		s.Suggestion = "请检查磁盘空间和数据库文件权限"
	}
	return s
}

// RecordFailure 职责：记录业务失败。使用：写入、导出和扫描异常时调用。边界：无错误时跳过。
func RecordFailure(event string, err error) contract.Status {
	if err != nil {
		systemHelper.RecordFailure("seed", "search", event, "地图种子操作失败", err, nil)
	}
	return Status(err)
}
