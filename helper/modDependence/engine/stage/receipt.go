package stage

// 文件职责：用内容摘要确认新归档缓存仍对应本次下载。
// 使用：已验证 ZIP 发布和再次命中时。
// 边界：无摘要的原有 ZIP 仍按历史规则校验；摘要只用于发现磁盘内容误替换或损坏。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/engine/domain"
)

// 职责：核对新缓存的内容摘要。使用：在私有 ZIP 快照上验证。边界：接受与当前 ZIP 一致的已提交或待提交摘要，兼容原有无摘要缓存。
func verifyArchiveReceipt(ctx context.Context, snapshot, cache string) error {
	expected, stableErr := readArchiveReceipt(ctx, cache+".sha256")
	actual, err := archiveDigest(ctx, snapshot)
	if err != nil {
		return err
	}
	if stableErr == nil && expected == actual {
		return nil
	}
	pending, pendingErr := readArchiveReceipt(ctx, cache+".sha256.pending")
	if (pendingErr == nil && pending == actual) || (os.IsNotExist(stableErr) && os.IsNotExist(pendingErr)) {
		return nil
	}
	if stableErr != nil && !os.IsNotExist(stableErr) {
		return stableErr
	}
	if pendingErr != nil && !os.IsNotExist(pendingErr) {
		return pendingErr
	}
	return fmt.Errorf("ZIP 缓存与已记录的下载内容不一致")
}

// 职责：读取一份完整的归档摘要。使用：命中检查和中断恢复。边界：区分不存在和损坏，不读取链接或特殊文件。
func readArchiveReceipt(ctx context.Context, name string) (string, error) {
	root, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return "", err
	}
	defer root.Close()
	file, info, err := openRegular(root, filepath.Base(name))
	if err != nil {
		return "", err
	}
	defer file.Close()
	if info.Size() != sha256.Size*2 {
		return "", fmt.Errorf("ZIP 缓存摘要无效")
	}
	content, err := io.ReadAll(io.LimitReader(contextInput{ctx, file}, sha256.Size*2+1))
	if err != nil {
		return "", err
	}
	if _, err := hex.DecodeString(string(content)); err != nil || len(content) != sha256.Size*2 {
		return "", fmt.Errorf("ZIP 缓存摘要无效")
	}
	return string(content), nil
}

// 职责：计算私有 ZIP 的摘要。使用：缓存验证或发布。边界：分块响应取消，摘要不用于网络签名验证。
func archiveDigest(ctx context.Context, path string) (string, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	defer root.Close()
	file, info, err := openRegular(root, filepath.Base(path))
	if err != nil {
		return "", err
	}
	defer file.Close()
	if info.Size() > maxArchiveBytes {
		return "", fmt.Errorf("ZIP 缓存超出大小限制")
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(contextInput{ctx, file}, maxArchiveBytes+1))
	if err != nil {
		return "", err
	}
	current, err := root.Lstat(filepath.Base(path))
	if err != nil {
		return "", err
	}
	if n != info.Size() || !sameSnapshot(info, current) {
		return "", fmt.Errorf("计算摘要时 ZIP 缓存发生变化")
	}
	return hex.EncodeToString(hash.Sum(nil)), domain.Check(ctx)
}

// 职责：写出与 ZIP 同卷的私有摘要。使用：准备缓存发布。边界：已有目录或特殊对象时不能发布，调用方清理临时文件。
func stageReceipt(ctx context.Context, snapshot, cache string) (string, bool) {
	digest, err := archiveDigest(ctx, snapshot)
	if err != nil {
		return "", false
	}
	file, err := os.CreateTemp(filepath.Dir(cache), ".engine-sha256-")
	if err != nil {
		return "", false
	}
	_, writeErr := io.WriteString(file, digest)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		_ = os.Remove(file.Name())
		return "", false
	}
	return file.Name(), true
}

// 职责：检查缓存目标是否允许写入。使用：归档及摘要发布前。边界：只替换普通文件，保留外部占用。
func cacheReplaceable(path string) bool {
	info, err := os.Lstat(path)
	return os.IsNotExist(err) || (err == nil && info.Mode().IsRegular())
}
