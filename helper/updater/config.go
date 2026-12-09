package updater

// 文件职责：集中保存 DysonSphereBox 应用自更新的资产配置与网络时限。
// 使用：更新检查、Release 应用、校验器创建和平台资产解析模块读取这些常量。
// 边界：仅承载当前应用自更新元数据，不用于 Mod 下载、插件安装或其它远端资源。

import "time"

// 应用更新常量组集中描述 DysonSphereBox 自更新所需的校验资源与网络时限。
// 职责：保存校验清单和压缩包内命令名等稳定配置。
// 使用：由检查更新、下载资产、校验文件和解压可执行文件的 helper 共同读取。
// 边界：仅承载当前应用的更新元数据，不用于 Mod 下载、插件安装或其它远端资源。
const (
	// appUpdateCheckTimeout 职责：限定一次渠道检测耗时；使用：检查及确认版本；边界：不限制安装包下载。
	appUpdateCheckTimeout = 30 * time.Second
	// appUpdatePeerGraceTimeout 职责：限制已有有效版本后的比对等待；使用：并发检查；边界：无有效候选时不启动。
	appUpdatePeerGraceTimeout = 10 * time.Second
	// appUpdateDownloadTimeout 职责：限制安装包和校验文件整体耗时；使用：下载准备；边界：不控制退出安装。
	appUpdateDownloadTimeout = 60 * time.Minute
	// appUpdateChecksum 表示 Release 附带的校验清单文件名。
	// 职责：指定 go-selfupdate 校验链中唯一的 checksum 文件。
	// 使用：client.New 与 apply.PrepareRelease 创建校验器时读取。
	// 边界：缺失时视为更新资产不可信并返回错误，不自动跳过校验。
	appUpdateChecksum = "checksums.txt"
	// appUpdateCommand 表示压缩包内应用可执行文件的基础名称。
	// 职责：让解压逻辑在 Release 资产中找到实际命令文件。
	// 使用：archiveExecutableName 根据平台补齐可执行文件名时读取。
	// 边界：不代表当前进程路径，当前路径由 go-selfupdate 解析。
	appUpdateCommand = "DysonSphereBox"
)
