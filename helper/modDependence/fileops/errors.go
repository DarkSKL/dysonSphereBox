package fileops

// 文件职责：声明 Mod 依赖文件操作链路共用的错误和稳定目录名。
// 使用：安装器、下载器、解压器和回滚逻辑通过这些值统一识别取消状态与缓存根目录。
// 边界：只提供共享常量和错误分类，不执行文件读写或记录数据库状态。

import "errors"

// ErrInstallCancelled 表示文件复制过程被上层安装上下文取消。
// 职责：提供文件复制、下载和安装流程共用的取消哨兵错误。
// 使用：复制器、下载器和安装器用 errors.Is 判断用户取消，服务层据此展示“已取消”而不是普通失败。
// 边界：该错误只描述主动取消，不代表网络、磁盘或权限故障。
var ErrInstallCancelled = errors.New("安装已取消")

// ErrRollbackFailed 职责：标记操作失败后未能完整回滚；使用：任务终态、前端提示及审计分类；边界：恢复证据由负责回滚的模块保留。
var ErrRollbackFailed = errors.New("模组回滚失败，已保留恢复证据")

// WithRollback 职责：同时保留原操作错误、回滚错误和回滚失败标记；使用：失败后已尝试回滚的返回点；边界：回滚成功时原样返回 cause。
func WithRollback(cause, rollback error) error {
	if rollback == nil {
		return cause
	}
	return errors.Join(cause, ErrRollbackFailed, rollback)
}

// BufferRootDirName 表示可执行文件旁统一安装缓存根目录名。
// 职责：集中定义 Mod 安装相关缓存根目录的稳定名称。
// 使用：BepInEx、旧版安装器和新版安装器在构造下载、解压缓存目录时复用。
// 边界：这里只定义目录名，不负责创建目录或清理缓存内容。
const BufferRootDirName = "buffer"
