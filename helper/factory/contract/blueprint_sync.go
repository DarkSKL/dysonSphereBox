package factorycontract

// BlueprintSyncTarget 描述一次原生文件选择。用途是显示已选目标并继续本次编辑，无需前端再提交路径。
type BlueprintSyncTarget struct {
	// Token 只在当前编辑器会话有效，取消选择返回空值。
	Token string `json:"token"`
	// Path 供显示和核对，后续写入只接受 Token。
	Path string `json:"path"`
	// Original 只在选中了已有的有效游戏蓝图时返回，用户可直接打开编辑或单独确认覆盖。
	Original string `json:"original"`
}
