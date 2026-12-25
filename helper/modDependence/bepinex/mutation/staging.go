package mutation

// 文件职责：独占创建框架暂存副本并记录每个新对象。使用：框架事务登记前。边界：跳过任何未能证明由本轮创建的对象。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
)

// copyPrepared 职责：按来源树逐项创建并记录身份。使用：同卷暂存。边界：失败时仍返回已取得的新对象证据。
func (log *journal) copyPrepared(ctx context.Context, staging *os.Root, slot, source string, entries []tree.Entry) ([]tree.Entry, error) {
	created := make([]tree.Entry, 0, len(entries))
	for _, item := range entries {
		if ctx.Err() != nil {
			return created, fileops.ErrInstallCancelled
		}
		if err := log.checkStage(false); err != nil {
			return created, err
		}
		name := filepath.Join(slot, item.Relative)
		if item.Dir {
			if err := staging.Mkdir(name, 0o755); err != nil {
				return created, err
			}
			info, err := staging.Lstat(name)
			if err != nil {
				return created, err
			}
			item.ID, err = stagedIdentity(staging, name, info)
			if err != nil {
				return created, err
			}
			created = append(created, item)
			continue
		}
		newFile, err := copyPreparedFile(ctx, staging, name, filepath.Join(source, item.Relative), item)
		if newFile.ID != "" {
			created = append(created, newFile)
		}
		if err != nil {
			return created, err
		}
	}
	return created, nil
}

// copyPreparedFile 职责：创建独占副本并记录成功写入的摘要。使用：暂存普通文件。边界：同名对象永不截断，摘要以本轮实际写入为准。
func copyPreparedFile(ctx context.Context, staging *os.Root, name, sourcePath string, expected tree.Entry) (tree.Entry, error) {
	result := tree.Entry{Relative: expected.Relative}
	source, err := os.Open(sourcePath)
	if err != nil {
		return result, err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return result, err
	}
	current, err := os.Lstat(sourcePath)
	if err != nil || !os.SameFile(info, current) || !info.Mode().IsRegular() {
		return result, fmt.Errorf("框架文件来源已变化: %s", sourcePath)
	}
	if id, err := fileops.FileIdentity(sourcePath); err != nil || id != expected.ID {
		return result, fmt.Errorf("框架文件来源已变化: %s", sourcePath)
	}
	target, err := staging.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return result, err
	}
	opened, err := target.Stat()
	if err != nil {
		return result, errors.Join(err, target.Close())
	}
	result.ID, err = stagedIdentity(staging, name, opened)
	if err != nil {
		return result, errors.Join(err, target.Close())
	}
	digest := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(target, digest), stageReader{ctx: ctx, source: source})
	result.Digest = hex.EncodeToString(digest.Sum(nil))
	if err := errors.Join(copyErr, target.Close()); err != nil {
		return result, err
	}
	if result.Digest != expected.Digest {
		return result, fmt.Errorf("框架文件内容在准备期间已变化: %s", sourcePath)
	}
	return result, nil
}

// stagedIdentity 职责：将新建对象与路径身份绑定。使用：创建对象后立即取证。边界：只接受锚定目录内仍指向原对象的路径。
func stagedIdentity(staging *os.Root, name string, created os.FileInfo) (string, error) {
	path := filepath.Join(staging.Name(), name)
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return "", err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(current, created) {
		return "", fmt.Errorf("框架暂存对象已被替换: %s", path)
	}
	return id, nil
}

// stageReader 职责：让正在复制的暂存文件响应取消。使用：以流式复制来源。边界：取消后不再读取来源。
type stageReader struct {
	ctx    context.Context
	source io.Reader
}

// Read 职责：复制时检查取消信号。使用：io.Copy 按块调用。边界：使用安装的统一取消错误。
func (reader stageReader) Read(buffer []byte) (int, error) {
	if reader.ctx.Err() != nil {
		return 0, fileops.ErrInstallCancelled
	}
	return reader.source.Read(buffer)
}
