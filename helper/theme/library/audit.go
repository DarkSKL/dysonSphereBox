package library

// 文件职责：构造本机主题操作日志。使用：主题服务在事务成功后记录。边界：不包含素材路径、配置正文、用户凭据或作品名称。

import (
	"DysonSphereBox/constant/logging"
	system "DysonSphereBox/helper/system"
)

// Record 职责：仅记录动作、作品编号及修订号；使用：本地持久化、入口变化；边界：日志失败不改变业务结果。
func Record(event, action, id string, revision int64) {
	system.RecordLogSilently(system.LogEntry{
		Action: action, Level: logging.Info, Source: "backend.themes", Namespace: "system.themes." + event,
		Reason: "已核对当前登录和操作权限，本机主题操作成功", Handler: logging.User,
		Data: map[string]any{"workId": id, "revision": revision},
	})
}
