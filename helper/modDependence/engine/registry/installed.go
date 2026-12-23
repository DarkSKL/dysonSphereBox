package registry

// 文件职责：定义稳定安装状态及显式数据库的根包存在性查询。
// 使用：安装引擎在同键复用和卸载之前调用。
// 边界：不读取全局配置，不判断磁盘文件和来源暂停。

import (
	"fmt"
	"strings"

	installstate "DysonSphereBox/constant/modDependence/install"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// stableState 职责：兼容现行和历史稳定状态；使用：包查询；边界：只匹配已安装、空串和 NULL。
const stableState = "(install_state = ? OR install_state = '' OR install_state IS NULL)"

// Installed 返回根包是否有稳定的安装登记。
// 职责：确认同版跳过所需的登记前提；使用：安装引擎复用检查；边界：游戏根、文件证据和暂停状态由归属层核验。
func Installed(db *gorm.DB, key string) (bool, error) {
	if db == nil {
		return false, fmt.Errorf("安装登记数据库未初始化")
	}
	var count int64
	err := db.Model(&installed.ModInstalledPackage{}).
		Where("package_key = ?", strings.TrimSpace(key)).
		Where(stableState, installstate.StateInstalled).
		Count(&count).Error
	return count > 0, err
}
