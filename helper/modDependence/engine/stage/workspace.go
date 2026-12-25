package stage

// 文件职责：登记和回收组件准备目录。使用：成功准备、正常释放及持模组写入许可的启动恢复。
// 边界：凭据独立于 SQLite，回收由 engine/tree 复核文件和目录，系统临时目录只使用进程内证据。

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	system "DysonSphereBox/helper/system"
)

// 职责：限制凭据读取量。使用：登记及恢复锁区。边界：超限保留目录。
const maxWorkspaceReceipt = 16 << 20

// 职责：绑定一个工作区及其中的对象。使用：进程内释放及跨进程凭据。边界：相对坐标限定于当前客户端缓存。
type workspaceReceipt struct {
	Version int          `json:"version"` // 格式版本。
	Owner   string       `json:"owner"`   // 本机可执行文件路径。
	Parent  string       `json:"parent"`  // 缓存父目录身份。
	Name    string       `json:"name"`    // 工作区目录名。
	Record  string       `json:"record"`  // 凭据文件自身的身份。
	Entries []tree.Entry `json:"entries"` // 由父及子排序的文件树证据。
}

// 职责：持有当前工作区与其在途锁。使用：Prepare。边界：错误路径只用此前已记录的证据。
type workspace struct {
	path        string
	proof       workspaceReceipt
	objects     map[string]tree.Entry // 只收录写入时取得的证据。
	recoverable bool                  // 跨卷和中转目录仅允许在内存中回收。
	file        *os.File              // 持有直到释放结束，进程退出由系统解除锁。
	record      tree.Entry            // 已写入凭据的身份和摘要。
}

// 职责：记录新建的空工作区。使用：MkdirTemp 成功后。边界：凭据失败不改变组件安装结果。
func trackWorkspace(path string, recoverable bool) *workspace {
	work := &workspace{path: path, recoverable: recoverable, objects: make(map[string]tree.Entry)}
	parent, parentErr := fileops.FileIdentity(filepath.Dir(path))
	id, rootErr := fileops.FileIdentity(path)
	if err := errors.Join(parentErr, rootErr); err != nil {
		work.diagnose(err)
		return work
	}
	work.proof = workspaceReceipt{Version: 1, Parent: parent, Name: filepath.Base(path)}
	work.objects["."] = tree.Entry{Relative: ".", ID: id, Dir: true}
	return work
}

// 职责：封存已经记录的写入证据。使用：交付文件计划前或失败收尾时。边界：不扫描或补认当前目录中的对象。
func (work *workspace) seal() {
	work.collectProof()
	if work.recoverable && len(work.proof.Entries) != 0 && tree.Valid(work.proof.Entries) {
		work.diagnose(work.publishReceipt())
	}
}

// 职责：把写入时证据按父目录在前的顺序组成清单。使用：封存和失败收尾。边界：不补登记未记录的对象。
func (work *workspace) collectProof() {
	if work.rootID() == "" || len(work.proof.Entries) != 0 {
		return
	}
	work.proof.Entries = append(work.proof.Entries, work.objects["."])
	var names []string
	for name := range work.objects {
		if name != "." {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		work.proof.Entries = append(work.proof.Entries, work.objects[name])
	}
}

// 职责：取出创建时的根目录身份。使用：写入和封存。边界：空身份不授权清理。
func (work *workspace) rootID() string { return work.objects["."].ID }

// 职责：排他登记凭据并保持锁。使用：缓存中的准备已封存工作区。边界：写入中断留下的残缺凭据不授权回收。
func (work *workspace) publishReceipt() error {
	owner, err := workspaceOwner()
	if err != nil {
		return err
	}
	parent, err := openWorkspaceParent(filepath.Dir(work.path), work.proof.Parent)
	if err != nil {
		return err
	}
	defer parent.Close()
	name := workspaceReceiptName(work.proof.Name)
	file, err := parent.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	work.file = file
	locked, err := lockWorkspaceReceipt(file)
	if err != nil || !locked {
		return fmt.Errorf("无法锁定新建暂存凭据：%v", err)
	}
	id, err := workspaceReceiptID(parent, name, file)
	if err != nil {
		return err
	}
	work.proof.Owner, work.proof.Record = owner, id
	work.record = workspaceRecordEntry(id, nil)
	raw, err := json.Marshal(work.proof)
	if err != nil || len(raw) >= maxWorkspaceReceipt {
		return fmt.Errorf("暂存凭据无法编码或大小超限：%s", name)
	}
	n, err := file.Write(raw)
	work.record = workspaceRecordEntry(id, raw[:n])
	if err != nil {
		return err
	}
	return file.Sync()
}

// 职责：正常释放已验证的工作区。使用：Prepare 失败及调用方结束。边界：回收失败保留原凭据供重试，诊断不改变安装结果。
func (work *workspace) release() {
	defer func() {
		if work.file != nil {
			_ = work.file.Close()
		}
	}()
	if work.proof.Parent == "" {
		return
	}
	work.collectProof()
	parent := filepath.Dir(work.path)
	if err := work.proof.remove(parent); err != nil {
		if work.file == nil {
			work.seal()
		}
		work.diagnose(err)
		return
	}
	if work.record.ID != "" {
		_ = work.file.Close()
		work.diagnose(tree.RemoveVerified(filepath.Join(parent, workspaceReceiptName(work.proof.Name)), []tree.Entry{work.record}))
	}
}

// 职责：退役一次失败下载或缓存候选的私有快照。使用：尝试下一来源前。边界：同名外部文件保留，禁止无凭据删除。
func (work *workspace) removeFile(path string) error {
	rel, err := filepath.Rel(work.path, path)
	if err != nil {
		return err
	}
	key := workspaceKey(rel)
	entry, known := work.objects[key]
	if !known {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("暂存文件没有创建凭据：%s", path)
	}
	root, err := openWorkspaceParent(work.path, work.rootID())
	if err != nil {
		return err
	}
	defer root.Close()
	entry.Relative = "."
	if err := tree.RemoveVerified(path, []tree.Entry{entry}); err != nil {
		return err
	}
	delete(work.objects, key)
	return nil
}

// RecoverWorkspaces 职责：回收已经中断的准备目录。使用：模组恢复协调器在写入许可内调用。边界：只检查当前客户端缓存中的凭据。
func RecoverWorkspaces() error {
	buffer, err := Dir()
	if err != nil {
		return err
	}
	return recoverWorkspaces(buffer)
}

// 职责：逐条处理本机准备凭据。使用：资源页及启动恢复。边界：不扫描准备目录前缀或系统临时目录来猜测所有权。
func recoverWorkspaces(buffer string) error {
	parent, err := openWorkspaceParent(buffer, "")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	owner, err := workspaceOwner()
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(parent.FS(), ".")
	if err != nil {
		return err
	}
	var failures []error
	for _, entry := range entries {
		name := entry.Name()
		base := strings.TrimSuffix(strings.TrimPrefix(name, "."), ".json")
		if name != workspaceReceiptName(base) || !workspaceGeneratedName(base) {
			continue
		}
		if err := recoverWorkspace(parent, name, base, owner); err != nil {
			failures = append(failures, fmt.Errorf("%s：%w", name, err))
		}
	}
	return errors.Join(failures...)
}

// 职责：持凭据锁核对并回收一个工作区。使用：恢复扫描。边界：在途、异客户端和证据异常的目录保留。
func recoverWorkspace(parent *os.Root, name, base, owner string) error {
	file, _, err := openRegular(parent, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	locked, err := lockWorkspaceReceipt(file)
	if err != nil || !locked {
		return err
	}
	id, err := workspaceReceiptID(parent, name, file)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxWorkspaceReceipt))
	if err != nil {
		return err
	}
	var proof workspaceReceipt
	if len(raw) >= maxWorkspaceReceipt || json.Unmarshal(raw, &proof) != nil {
		return fmt.Errorf("暂存凭据不完整或无法读取")
	}
	if proof.Owner != owner && proof.Owner != "" {
		return nil
	}
	current, err := workspaceReceiptID(parent, name, file)
	if err != nil || current != id || proof.Version != 1 || proof.Owner != owner || proof.Record != id || proof.Name != base ||
		proof.Parent == "" || len(proof.Entries) == 0 || !proof.Entries[0].Dir || !tree.Valid(proof.Entries) {
		return fmt.Errorf("暂存凭据的身份、坐标或清单无效")
	}
	if err := proof.remove(parent.Name()); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return tree.RemoveVerified(filepath.Join(parent.Name(), name), []tree.Entry{workspaceRecordEntry(id, raw)})
}

// 职责：核对缓存父目录后执行树回收。使用：释放和恢复。边界：tree 验证原对象、内容和新增文件，允许已删除条目缺失。
func (proof workspaceReceipt) remove(parent string) error {
	root, err := openWorkspaceParent(parent, proof.Parent)
	if err != nil {
		return err
	}
	defer root.Close()
	return tree.RemoveVerified(filepath.Join(parent, proof.Name), proof.Entries)
}

// 职责：打开真实缓存并复核其身份。使用：凭据及工作区回收。边界：不接受链接或目录替换。
func openWorkspaceParent(path, expected string) (*os.Root, error) {
	if err := directoryChain(path, false); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	anchored, anchorErr := root.Stat(".")
	current, statErr := os.Lstat(path)
	id, identityErr := fileops.FileIdentity(path)
	if anchorErr != nil || statErr != nil || identityErr != nil || !os.SameFile(anchored, current) || (expected != "" && id != expected) {
		_ = root.Close()
		return nil, fmt.Errorf("暂存父目录已变化：%s", path)
	}
	return root, nil
}

// 职责：将凭据身份与打开的句柄配对。使用：创建和恢复。边界：复制的同内容凭据不授权删除。
func workspaceReceiptID(parent *os.Root, name string, file *os.File) (string, error) {
	id, err := fileops.FileIdentity(filepath.Join(parent.Name(), name))
	if err != nil {
		return "", err
	}
	current, statErr := os.Lstat(filepath.Join(parent.Name(), name))
	opened, openErr := file.Stat()
	if statErr != nil || openErr != nil || !current.Mode().IsRegular() || !os.SameFile(current, opened) {
		return "", fmt.Errorf("暂存凭据已变化：%s", name)
	}
	return id, nil
}

// 职责：使用已经读写的凭据内容生成退役证据。使用：释放和恢复。边界：只摘要小型凭据，不读取模组文件。
func workspaceRecordEntry(id string, raw []byte) tree.Entry {
	return tree.Entry{Relative: ".", ID: id, Digest: fmt.Sprintf("%x", sha256.Sum256(raw))}
}

// 职责：绑定到本机客户端路径。使用：选择可恢复凭据。边界：区分同目录的其他可执行文件。
func workspaceOwner() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// 职责：生成工作区对应的同级凭据名。使用：创建及恢复。边界：名称本身不代表所有权。
func workspaceReceiptName(base string) string { return "." + base + ".json" }

// 职责：识别 MkdirTemp 的工作区名称。使用：定位候选凭据。边界：不能仅凭前缀判定归属。
func workspaceGeneratedName(name string) bool {
	suffix, ok := strings.CutPrefix(name, "engine-stage-")
	return ok && suffix != "" && len(suffix) <= 20 && strings.Trim(suffix, "0123456789") == ""
}

// 职责：记录工作区封存和清理异常。使用：准备和释放。边界：不访问数据库，不影响安装结果。
func (work *workspace) diagnose(err error) {
	if err != nil {
		system.RecordFailure("modDependence", "workspace", "cleanup", "保留无法安全回收的组件暂存", err, map[string]interface{}{"path": work.path})
	}
}
