//go:build !windows

package localmodel

// 文件职责：为非 Windows 宿主提供本地模型的只读资源判断。
// 使用：非 Windows 平台的远程模型会话。边界：不启动 Windows 引擎，不伪造本地推理结果。

import "errors"

// process 职责：对齐平台生命周期接口；使用：共用 Manager 代码；边界：此平台不创建真实进程。
type process struct{}

// launch 职责：拒绝不支持的引擎启动；使用：本地模型获取；边界：不能悄悄回退到联网模型。
func launch(string, []string) (*process, error) {
	return nil, errors.New("当前平台不支持 Windows 本地模型引擎")
}

// alive 职责：报告无进程存活；使用：状态读取；边界：不访问系统进程表。
func (*process) alive() bool { return false }

// close 职责：对齐资源回收；使用：关闭空宿主；边界：没有系统句柄。
func (*process) close() {}

// BackendOrder 职责：提供资源目录的候选后端；使用：检查已安装文件；边界：自动选择只检查 CPU 文件，不探测硬件。
func BackendOrder(preference string) []string {
	if preference == "" || preference == "auto" {
		return []string{"cpu"}
	}
	return []string{preference}
}

// PreferredBackend 职责：返回资源目录的首选后端；使用：跨平台展示；边界：不表示可启动。
func PreferredBackend(preference string) string { return BackendOrder(preference)[0] }
