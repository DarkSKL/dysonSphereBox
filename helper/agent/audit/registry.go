package audit

// 文件职责：记录游戏助手注册任务的实例及会话选择。
// 使用：服务在注册成功后写入统一系统日志；边界：只记录标识、版本和决策，不保存权限凭据或任务内容。

import (
	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/constant/logging"
	"DysonSphereBox/helper/agent/registry"
	systemHelper "DysonSphereBox/helper/system"
)

// RecordTaskRegistration 职责：记录任务注册与会话选择原因；使用：游戏助手运行前；边界：日志失败不影响运行。
func RecordTaskRegistration(sessionID, groupID string, lease registry.Lease) {
	data := entryData(sessionID, groupID)
	data["taskId"] = lease.TaskID
	data["instanceId"] = lease.InstanceID
	data["taskSessionId"] = lease.SessionID
	data["role"] = lease.Role
	data["skillVersion"] = lease.SkillVersion
	data["policyVersion"] = lease.PolicyVersion
	data["selectionReason"] = lease.Reason
	data["result"] = "success"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action: "注册游戏智能体任务", Level: logging.Info, Source: agentConstant.LogSourceAgent,
		Reason: "按任务链选择独立或复用的智能体会话", Namespace: agentConstant.LogNamespaceRegistry + "." + agentConstant.LogEventTaskRegistered,
		Handler: handlerForGroup(groupID), OperationID: groupID, Data: data,
	})
}
