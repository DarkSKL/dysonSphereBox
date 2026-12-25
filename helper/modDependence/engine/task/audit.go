package task

// 文件职责：为模组任务阶段和业务审计提供统一的操作关联。
// 使用：工作流把本次 Run 交给审计入口，暂停与取消由任务层记录。
// 边界：不按包 key 猜测执行身份，不写入原包 DTO 或原始下载响应。

import (
	"time"

	"DysonSphereBox/constant/logging"
	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/helper/modDependence/installer/contract"
	systemHelper "DysonSphereBox/helper/system"
)

// Apply 职责：补充本次运行的操作号、耗时和最近阶段；使用：安装与卸载审计；边界：缺少 Run 时保留调用方传入的字段。
func Apply(entry systemHelper.LogEntry, run *Run) systemHelper.LogEntry {
	if run == nil {
		return entry
	}
	coordinator.Lock()
	stage := run.lastStage
	coordinator.Unlock()
	entry.OperationID = run.id
	if entry.Handler == "" {
		entry.Handler = logging.User
	}
	data := make(map[string]interface{}, len(entry.Data)+3)
	for key, value := range entry.Data {
		data[key] = value
	}
	data["durationMs"] = time.Since(run.begin).Milliseconds()
	if stage != "" {
		data["lastProgress"] = stage
	}
	if run.action != "" {
		data["operation"] = run.action
	}
	entry.Data = data
	return entry
}

// record 职责：记录需要追踪的任务状态；使用：暂停、取消或进度写入出错；边界：日志系统统一脱敏，普通失败由业务审计负责。
func (run *Run) record(action, level string, snapshot contract.InstallProgressSnapshot, err error) {
	data := map[string]interface{}{"packageKey": run.key, "stage": snapshot.Stage, "state": snapshot.State,
		"percent": snapshot.Percent, "result": snapshot.State}
	if snapshot.Conflict != nil {
		data["conflict"] = snapshot.Conflict
	}
	if err != nil {
		data["error"] = diagnostics.ErrorData(err)
	}
	systemHelper.RecordLogSilently(Apply(systemHelper.LogEntry{Action: action, Level: level, Source: "backend.installer",
		Reason: "模组任务阶段变化", Namespace: "modDependence.installer.stage", Handler: logging.User, Data: data}, run))
}
