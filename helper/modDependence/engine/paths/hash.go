package paths

// 文件职责：读取并计算安装文件的摘要与字节数。
// 使用：安装计划和归属检查核对文件内容时调用。
// 边界：只读取调用方指定的文件，路径安全由调用方验证。

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// SHA256 返回文件内容的小写十六进制摘要和读取字节数。
// 职责：生成内容指纹；使用：文件登记和校验；边界：打开或读取失败时返回错误。
func SHA256(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()

	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}
