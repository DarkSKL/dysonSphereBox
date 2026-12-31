//go:build !windows

package apply

import "errors"

// StartAfterExit 在没有 Windows 更新助手的平台明确拒绝自动替换。
func (prepared *PreparedUpdate) StartAfterExit(parentPID int) error {
	return errors.New("当前平台不支持退出后自动更新")
}
