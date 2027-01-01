//go:build !windows || !amd64

package layoutgpu

import "errors"

func openDevice() (device, error) {
	return nil, errors.New("此平台使用 CPU 生成")
}
