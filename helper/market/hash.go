package market

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
)

// NormalizeVersionLabel 职责：按市场协议归一化版本号；使用：客户端版本冲突预检；边界：只剥离一个前导 v。
func NormalizeVersionLabel(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) > 0 && (value[0] == 'v' || value[0] == 'V') {
		value = value[1:]
	}
	return strings.ToLower(value)
}

// FileSHA256 职责：流式计算普通文件摘要；使用：发布前去重和文件预检；边界：目录及不可读文件返回错误。
func FileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", os.ErrInvalid
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// SHA256Matches 职责：比较普通文件与十六进制摘要；使用：Wails 实时预检；边界：空摘要、目录和非法摘要均返回 false。
func SHA256Matches(path, expected string) (bool, error) {
	if strings.TrimSpace(expected) == "" || len(strings.TrimSpace(expected)) != sha256.Size*2 {
		return false, nil
	}
	if _, err := hex.DecodeString(strings.TrimSpace(expected)); err != nil {
		return false, nil
	}
	actual, err := FileSHA256(path)
	if err != nil {
		return false, nil
	}
	return strings.EqualFold(actual, strings.TrimSpace(expected)), nil
}
