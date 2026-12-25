package registry

// 文件职责：定义已安装登记的安装和卸载变更计划。
// 使用：上层根据计划核验并变更文件，然后在同一业务事务中提交登记。
// 边界：计划只包含数据库变更和供调用方核验的文件记录。

import (
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
)

// Install 表示一组安装或版本迁移的登记变更。
// 职责：提供旧文件和组件回收范围；使用：安装引擎先处理文件再调用 Save；边界：Retired 中的记录仍需验证归属。
type Install struct {
	// Retired 职责：列出不再登记且未被其他有效归属保留的旧目标；使用：文件退役计划；边界：排除本次写入的同路径。
	Retired []installed.ModInstalledFile
	// Replacements 职责：记录旧组件到新组件的映射；使用：迁移引用和来源备份；边界：只包含同来源身份的版本替换。
	Replacements map[string]string
	// Dropped 职责：列出失去最后引用的非替换组件；使用：清理来源记录；边界：不重复列出 Replacements 中的键。
	Dropped []string
	// changes 职责：保留待提交登记；使用：Save；边界：调用方只能读取公开计划字段。
	changes changes
}

// Save 提交安装登记及关联变更。
// 职责：持久化整个计划；使用：调用方提供事务句柄；边界：不打开事务、不写文件。
func (plan *Install) Save(tx *gorm.DB) error {
	return plan.changes.save(tx)
}

// Removal 表示一个已安装根包的卸载计划。
// 职责：提供根包和文件共享状态；使用：卸载引擎处理文件并提交登记；边界：不决定实际文件操作。
type Removal struct {
	// Package 职责：标识将释放的已安装根包；使用：卸载结果与归属核验；边界：来自稳定登记。
	Package installed.ModInstalledPackage
	// Files 职责：列出卸载范围的文件及共享状态；使用：文件操作计划；边界：共享目标由其他归属保留。
	Files []RemovalFile
	// changes 职责：保留待提交登记；使用：Save；边界：调用方只能读取公开计划字段。
	changes changes
}

// RemovalFile 表示卸载可能影响的一条安装文件记录。
// 职责：附带其他归属的保留结论；使用：上层跳过共享目标；边界：实际移除仍需核验磁盘证据。
type RemovalFile struct {
	// Record 职责：保存现有文件登记；使用：卸载前核验；边界：仅作为活动目标的候选证据。
	Record installed.ModInstalledFile
	// Shared 职责：表示目标或组件仍有归属；使用：文件操作计划；边界：共享时不删除目标。
	Shared bool
}

// Save 提交卸载登记变更。
// 职责：释放根包及其引用，保留共享组件的登记；使用：调用方提供事务句柄；边界：不打开事务、不写文件。
func (plan *Removal) Save(tx *gorm.DB) error {
	return plan.changes.save(tx)
}
