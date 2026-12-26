package petwindow

// 文件职责：限制原生宿主退出时可交给主窗的错误提示。
// 使用：宿主只用固定文案构造故障，协调器通过 ExitMessage 读取。
// 边界：系统错误、资料目录、页面内容和异常原文均不得透传。

import "unicode/utf8"

// hostFailure 职责：标识宿主可公开的固定提示；使用：初始化、消息循环或绘制失败时返回。
// 边界：仅由本包用固定文本创建，禁止拼接路径、系统错误或页面输入。
type hostFailure string

// Error 职责：限制可见提示长度；使用：Run 调用方读取错误；边界：空、过长或非法编码直接降级，不截断中文。
func (failure hostFailure) Error() string {
	if len(failure) == 0 || len(failure) > 512 || !utf8.ValidString(string(failure)) {
		return "悬浮宠物窗口操作失败，请稍后重试"
	}
	return string(failure)
}

// ExitMessage 职责：将宿主终态转换为主窗提示；使用：协调器确认属于意外退出后调用。
// 边界：只接受本包的固定错误，未知错误及带外层细节的包装错误一律不取原文。
func ExitMessage(err error) string {
	if err == nil {
		return "悬浮宠物窗口已停止，可重新显示"
	}
	if failure, ok := err.(hostFailure); ok {
		return failure.Error()
	}
	return "悬浮宠物窗口启动失败，请稍后重试"
}
