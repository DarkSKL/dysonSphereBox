package market

// 文件职责：区分市场入库收尾失败的用户提示与诊断原因；使用：回滚尝试完成后；边界：不改变其它导入错误。

// importFinishFailure 职责：呈现收尾失败的回滚结果；使用：市场导入记录写入失败；边界：原始数据库错误保留在错误链。
type importFinishFailure struct {
	// cause 职责：保留原始错误链；使用：诊断和类型判断；边界：不直接展示。
	cause error
	// restore 职责：保留补偿失败经过及恢复路径；使用：提示用户保留的备份位置；边界：回滚成功为空。
	restore error
}

// Error 职责：返回可操作的导入失败提示；使用：Wails 错误展示；边界：只在回滚失败时显示恢复详情。
func (failure *importFinishFailure) Error() string {
	if failure.restore != nil {
		return "未能保存导入记录，导入回滚未完成：" + failure.restore.Error()
	}
	return "未能保存导入记录，已撤回本次写入，请重试。"
}

// Unwrap 职责：保留收尾和补偿原因；使用：诊断及内部 errors.Is/As；边界：不参与 Wails 文案序列化。
func (failure *importFinishFailure) Unwrap() error { return failure.cause }
