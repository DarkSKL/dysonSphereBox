package factory

// 文件职责：将整图同步到一次原生保存对话框选定的普通文件。
// 边界：只保存当前进程的一份授权，不跟随目录变更，不创建蓝图库条目，不在失效后自动重建文件。

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"DysonSphereBox/helper/blueprint"
	contract "DysonSphereBox/helper/factory/contract"
)

// BlueprintSync 在重复打开、异步编码回调、手动停止之间串行校验目标。零值表示尚未选择。
type BlueprintSync struct {
	mu     sync.Mutex
	token  string
	root   string
	path   string
	parent os.FileInfo
	last   syncVersion
}

// syncVersion 同时核对原文件身份和原始字节，保留 BOM 及换行差异。
type syncVersion struct {
	info os.FileInfo
	hash [sha256.Size]byte
}

var errSyncConflict = errors.New("游戏蓝图文件已被外部修改、替换或移除，已停止写入。请重新选择文件")

// syncFolder 只打开原生对话框选定的父目录，禁止经过子目录链接。不持有长期阻塞移动和删除的目录句柄。
func syncFolder(root, path string) (*os.Root, os.FileInfo, error) {
	relative, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsAbs(root) || !filepath.IsAbs(path) || !filepath.IsLocal(relative) || relative == "." ||
		!strings.EqualFold(filepath.Ext(path), ".txt") || strings.Contains(relative, ":") {
		return nil, nil, fmt.Errorf("请在游戏蓝图目录下选择 .txt 文件")
	}
	// 从已确认的根目录逐级打开，每次都比对目录身份。校验与实际写入共用同一个父目录句柄。
	rootInfo, err := os.Lstat(filepath.Clean(root))
	if err != nil || !rootInfo.IsDir() {
		return nil, nil, fmt.Errorf("同步目录缺失或包含链接，请重新选择")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil, err
	}
	info, err := dir.Stat(".")
	if err != nil || !os.SameFile(rootInfo, info) {
		dir.Close()
		return nil, nil, errSyncConflict
	}
	for _, name := range strings.Split(filepath.Dir(relative), string(filepath.Separator)) {
		if name == "." {
			continue
		}
		expected, err := dir.Lstat(name)
		if err != nil || !expected.IsDir() {
			dir.Close()
			return nil, nil, fmt.Errorf("同步目录缺失或包含链接，请重新选择")
		}
		next, err := dir.OpenRoot(name)
		dir.Close()
		if err != nil {
			return nil, nil, err
		}
		dir = next
		info, err = dir.Stat(".")
		if err != nil || !os.SameFile(expected, info) {
			dir.Close()
			return nil, nil, errSyncConflict
		}
	}
	return dir, info, nil
}

// syncRead 对原文件做有界读取。初次打开只接受空文件或可严格回读的生产蓝图，避免把同名笔记当成游戏蓝图。
func syncRead(dir *os.Root, name string, original *string) (syncVersion, error) {
	info, err := dir.Lstat(name)
	if os.IsNotExist(err) {
		return syncVersion{}, nil
	}
	if err != nil {
		return syncVersion{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > blueprint.MaxTextBytes {
		return syncVersion{}, fmt.Errorf("请选择不超过 8 MiB 的普通蓝图文件")
	}
	f, err := dir.Open(name)
	if err != nil {
		return syncVersion{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return syncVersion{}, errSyncConflict
	}
	raw, err := io.ReadAll(io.LimitReader(f, blueprint.MaxTextBytes+1))
	if err != nil {
		return syncVersion{}, err
	}
	current, err := dir.Lstat(name)
	if err != nil || !os.SameFile(info, current) || int64(len(raw)) != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return syncVersion{}, errSyncConflict
	}
	if original != nil && len(raw) > 0 {
		*original = strings.TrimPrefix(string(raw), "\ufeff")
		if _, err := blueprint.Decode(*original, true); err != nil {
			return syncVersion{}, fmt.Errorf("所选文件不是有效的游戏蓝图，请选择新的 .txt 文件")
		}
	}
	return syncVersion{info: current, hash: sha256.Sum256(raw)}, nil
}

// Select 职责：记录本次原生保存框的选择；边界：调用者不能传入来自前端的自由路径，选择本身不改动文件。
func (s *BlueprintSync) Select(root, path string) (contract.BlueprintSyncTarget, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, parent, err := syncFolder(root, path)
	if err != nil {
		return contract.BlueprintSyncTarget{}, err
	}
	defer dir.Close()
	var original string
	file, err := syncRead(dir, filepath.Base(path), &original)
	if err != nil {
		return contract.BlueprintSyncTarget{}, err
	}
	s.root, s.path, s.parent, s.last, s.token = root, path, parent, file, rand.Text()
	return contract.BlueprintSyncTarget{Path: path, Token: s.token, Original: original}, nil
}

// Close 只撤销对应的文件选择，迟到的关闭消息不能解除新工程的绑定。
func (s *BlueprintSync) Close(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == s.token {
		s.root, s.path, s.parent, s.last, s.token = "", "", nil, syncVersion{}, ""
	}
}

// Write 职责：严格回读整图，暂存后复核原文件，再发布新版本。边界：不截断原文件，不接受空工程或其他路径。
func (s *BlueprintSync) Write(root, token, text string) error {
	if len(text) > blueprint.MaxTextBytes {
		return fmt.Errorf("蓝图文本超过 8 MiB")
	}
	doc, err := blueprint.Decode(text, true)
	if err != nil {
		return err
	}
	if len(doc.Buildings) == 0 {
		return fmt.Errorf("空工程不会覆盖已有蓝图")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" || s.token != token {
		return fmt.Errorf("同步会话已结束，请重新选择文件")
	}
	if root == "" || root != s.root {
		return fmt.Errorf("游戏蓝图目录已变更，请重新选择文件")
	}
	dir, parent, err := syncFolder(root, s.path)
	if err != nil {
		return err
	}
	defer dir.Close()
	if !os.SameFile(parent, s.parent) {
		return errSyncConflict
	}
	name := filepath.Base(s.path)
	digest := sha256.Sum256([]byte(text))
	check := func() error {
		version, err := syncRead(dir, name, nil)
		if err != nil {
			return err
		}
		if version.hash != s.last.hash || (version.info == nil) != (s.last.info == nil) ||
			version.info != nil && (!os.SameFile(version.info, s.last.info) || !version.info.ModTime().Equal(s.last.info.ModTime())) {
			return errSyncConflict
		}
		return nil
	}
	if s.last.hash == digest {
		return check()
	}
	tmp := ".dsbox-blueprint-" + rand.Text() + ".tmp"
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	if _, err = f.WriteString(text); err == nil {
		err = f.Sync()
	}
	info, statErr := f.Stat()
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if statErr != nil {
		return statErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err = check(); err != nil {
		return err
	}
	if s.last.info == nil {
		// 首次发布不抢占对话框关闭后由别的进程创建的同名文件。
		err = dir.Link(tmp, name)
	} else {
		err = dir.Rename(tmp, name)
	}
	if err != nil {
		return fmt.Errorf("无法更新游戏蓝图，请检查目录权限或文件占用情况：%w", err)
	}
	current, err := dir.Lstat(name)
	if err != nil || !os.SameFile(info, current) {
		return errSyncConflict
	}
	s.last = syncVersion{info: current, hash: digest}
	return nil
}
