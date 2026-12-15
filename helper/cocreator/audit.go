package cocreator

// 文件职责：记录共创和账号治理的成功操作摘要。
// 使用：共创服务确认远端写入后；边界：不记录资料全文或治理理由。

import (
	"strings"

	"DysonSphereBox/constant/logging"
	"DysonSphereBox/helper/system"
)

// RecordWrite 职责：对接客户端统一操作日志；使用：共创与治理服务；边界：写日志失败不影响远端结果。
func RecordWrite(event, action string, userID uint) {
	var metadata map[string]interface{}
	if userID > 0 {
		metadata = map[string]interface{}{"userId": userID}
	}
	system.RecordLogSilently(system.LogEntry{
		Action: action, Level: logging.Info, Source: "backend.cocreator",
		Namespace: "community.cocreator." + strings.TrimPrefix(event, "community."), Handler: logging.User, Data: metadata,
	})
}
