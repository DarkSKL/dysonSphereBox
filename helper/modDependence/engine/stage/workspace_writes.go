package stage

// 文件职责：在创建对象和写入时收集工作区证据。使用：本地快照、下载和解压共用。边界：只登记独占创建的对象及本次写入的字节。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
)

// 职责：记录实际写入的文件内容与打开时的身份。使用：工作区独占创建后。边界：出错或取消也只记录已接受的字节。
type workspaceOutput struct {
	work  *workspace
	file  *os.File
	entry tree.Entry
	hash  hash.Hash
}

// Write 职责：同步记录文件实际写入的字节。使用：流式归档、下载和快照。边界：部分写入和磁盘错误按原样返回。
func (out *workspaceOutput) Write(data []byte) (int, error) {
	n, err := out.file.Write(data)
	_, _ = out.hash.Write(data[:n])
	return n, err
}

// Close 职责：结束写入并保存对象证据。使用：正常或失败的写入结束时。边界：不会事后读取路径来接管同名文件。
func (out *workspaceOutput) Close() error {
	if out.entry.ID != "" {
		out.entry.Digest = out.digest()
		out.work.objects[workspaceKey(out.entry.Relative)] = out.entry
	}
	return out.file.Close()
}

// 职责：提供写入阶段已有的摘要。使用：本地快照及 ZIP 文件计划。边界：不再读取文件内容。
func (out *workspaceOutput) digest() string { return hex.EncodeToString(out.hash.Sum(nil)) }

// 职责：排他创建暂存文件并登记其最初的身份。使用：三类工作区写入。边界：根或父目录置换后停止写入，既有文件不接管。
func (work *workspace) openOutput(name string, mode os.FileMode) (*workspaceOutput, error) {
	rel, err := filepath.Rel(work.path, name)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return nil, os.ErrInvalid
	}
	root, err := openWorkspaceParent(work.path, work.rootID())
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := work.checkDirectory(filepath.Dir(rel)); err != nil {
		return nil, err
	}
	file, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return nil, err
	}
	id, err := workspaceReceiptID(root, rel, file)
	work.diagnose(err)
	return &workspaceOutput{work: work, file: file, entry: tree.Entry{Relative: work.canonicalPath(rel), ID: id}, hash: sha256.New()}, nil
}

// 职责：创建并记录一个独立的解压根。使用：归档预检前。边界：不采用已有目录。
func (work *workspace) createExtractDir() (string, error) {
	root, err := openWorkspaceParent(work.path, work.rootID())
	if err != nil {
		return "", err
	}
	defer root.Close()
	path, err := os.MkdirTemp(work.path, "extract-")
	if err != nil {
		return "", err
	}
	return path, work.rememberDirectory(filepath.Base(path))
}

// 职责：逐级创建 ZIP 条目的父目录。使用：解压时。边界：已存在的目录必须是本轮早先创建的目录。
func (work *workspace) makeDirectories(name string) error {
	if name == "." {
		return nil
	}
	root, err := openWorkspaceParent(work.path, work.rootID())
	if err != nil {
		return err
	}
	defer root.Close()
	var current string
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if err := root.Mkdir(current, 0o755); err != nil {
			if !errors.Is(err, os.ErrExist) {
				return err
			}
			if err := work.checkDirectory(current); err != nil {
				return err
			}
		} else if err := work.rememberDirectory(current); err != nil {
			return err
		}
	}
	return nil
}

// 职责：紧随创建登记目录身份。使用：解压根及子目录。边界：调用者须已排他创建该目录。
func (work *workspace) rememberDirectory(name string) error {
	path := filepath.Join(work.path, name)
	id, err := fileops.FileIdentity(path)
	if err != nil {
		return err
	}
	work.objects[workspaceKey(name)] = tree.Entry{Relative: work.canonicalPath(name), ID: id, Dir: true}
	return nil
}

// 职责：逐层确认父目录仍是本轮创建的对象。使用：新写入前及遇到已有目录时。边界：同名外部目录不能作为输出路径。
func (work *workspace) checkDirectory(name string) error {
	for ; name != "."; name = filepath.Dir(name) {
		entry := work.objects[workspaceKey(name)]
		id, err := fileops.FileIdentity(filepath.Join(work.path, name))
		if err != nil || !entry.Dir || entry.ID != id {
			return fmt.Errorf("暂存目录已变化或没有创建凭据：%s", name)
		}
	}
	return nil
}

// 职责：按已创建目录的真实拼写登记子项。使用：ZIP 包混用 Windows 目录大小写时。边界：只规范本工作区已有父项。
func (work *workspace) canonicalPath(name string) string {
	if parent, known := work.objects[workspaceKey(filepath.Dir(name))]; known {
		return filepath.Join(parent.Relative, filepath.Base(name))
	}
	return name
}

// 职责：按本机规则查找对象。使用：目录身份与写入记录索引。边界：不用于定位允许工作区之外的路径。
func workspaceKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
