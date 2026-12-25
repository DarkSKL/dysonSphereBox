package modownership

// 文件职责：校验 BepInEx 路径、文件指纹并安全发布已核对的内容。
// 使用：安装、切换、卸载和恢复共用相同的根目录与内容规则。
// 边界：拒绝链接、非常规文件和未预期的目标变化，不主动清理不属于本次写入的文件。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/gamepath"
)

// CurrentRoot 职责：获取当前已配置的 BepInEx 绝对根。使用：每次写入和恢复之前调用。边界：游戏标记或绝对路径无效即拒绝。
func CurrentRoot() (string, error) {
	game, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(game) {
		return "", fmt.Errorf("游戏根目录必须为绝对路径")
	}
	return filepath.Join(game, "BepInEx"), nil
}

// CheckRoot 职责：防止用户等待确认期间改换游戏目录。使用：写入或恢复前再次核对。边界：不能沿用上一次启动时的路径。
func CheckRoot(root string) error {
	current, err := CurrentRoot()
	if err != nil {
		return err
	}
	if !paths.Equal(current, root) {
		return fmt.Errorf("游戏目录已变化，已保留原文件和备份，请切回原目录再操作")
	}
	return nil
}

// Relative 职责：核验游戏侧目标并统一为相对 BepInEx 的路径。使用：计划、归属记录和恢复证据。边界：限制在五类模组目录，拒绝目录冒充文件。
func Relative(root, target string) (string, error) {
	rel, err := relativePath(root, target)
	if err != nil {
		return "", err
	}
	return rel, checkChain(root, target)
}

// relativePath 职责：校验目标的逻辑范围。使用：安装计划及未落盘日志。边界：不检查目录链和文件类型。
func relativePath(root, target string) (string, error) {
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsAbs(root) || !filepath.IsAbs(target) || !filepath.IsLocal(rel) || !strings.EqualFold(filepath.Base(root), "BepInEx") {
		return "", fmt.Errorf("模组目标不在当前 BepInEx 目录：%s", target)
	}
	rel = filepath.ToSlash(rel)
	bucket, rest, _ := strings.Cut(rel, "/")
	switch strings.ToLower(bucket) {
	case "plugins", "patchers", "monomod", "core", "config":
	default:
		return "", fmt.Errorf("未知模组目标目录：%s", rel)
	}
	if rest == "" || strings.ContainsAny(rel, ":\x00") {
		return "", fmt.Errorf("无效模组相对路径：%s", rel)
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.TrimRight(part, ". ") != part {
			return "", fmt.Errorf("模组路径含不明确的文件名：%s", rel)
		}
	}
	return rel, nil
}

// IsConfig 职责：识别独立用户配置。使用：相对 BepInEx 的规范路径。边界：不会误判 plugins 内的同名子目录。
func IsConfig(relative string) bool {
	return strings.HasPrefix(strings.ToLower(filepath.ToSlash(relative)), "config/")
}

// errTargetDirectory 职责：标识普通目录占用文件名。使用：冲突预检。边界：符号链接和其他类型不转换为可跳过冲突。
var errTargetDirectory = errors.New("模组文件目标是目录")

// checkChain 职责：拒绝中间链接和目录替换。使用：校验资源、备份及游戏文件。边界：允许未来才创建的路径。
func checkChain(root, target string) error {
	if !filepath.IsAbs(root) || !fileops.IsSubPath(root, target) || paths.Equal(root, target) {
		return fmt.Errorf("文件路径越界：%s", target)
	}
	var targetDir bool
	for p := target; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil {
			if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return fmt.Errorf("拒绝跟随模组目录链接：%s", p)
			}
			targetDir = targetDir || p == target && info.IsDir()
			if p == target && !info.IsDir() && !info.Mode().IsRegular() {
				return fmt.Errorf("目标路径是目录或非常规文件，拒绝写入：%s", p)
			}
			if p != target && !info.IsDir() {
				return fmt.Errorf("模组路径包含非目录：%s", p)
			}
		}
		if paths.Equal(root, p) {
			break
		}
		if filepath.Dir(p) == p {
			return fmt.Errorf("模组目录边界无效")
		}
	}
	if targetDir {
		return fmt.Errorf("%w：%s", errTargetDirectory, target)
	}
	return nil
}

// CheckLibraryFile 职责：确认库源仍是指定资源目录内的文件。使用：启用和镜像修复前。边界：不展开用户环境变量。
func CheckLibraryFile(root, target string) error {
	if paths.Equal(root, target) && strings.EqualFold(filepath.Ext(target), ".dll") {
		return checkChain(filepath.Dir(root), target)
	}
	return checkChain(root, target)
}

// Digest 职责：读取常规文件摘要。使用：空摘要代表文件不存在。边界：其它错误均需终止操作。
func Digest(path string) (string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("拒绝操作非常规文件：%s", path)
	}
	hash, _, err := paths.SHA256(path)
	return hash, err
}

// CheckDigest 职责：对比计划与磁盘。使用：变更前后和还原前。边界：未知改动必须原样保留并提示。
func CheckDigest(path, want string) error {
	actual, err := Digest(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, want) {
		return fmt.Errorf("文件已被修改或替换，已保留，请核对后重试：%s", path)
	}
	return nil
}

// Publish 职责：在同目录暂存并校验，避免原地截断。使用：安装、启用及恢复文件。边界：已有配置不可替换，新文件提交不能抢占他人刚创建的路径。
// 逻辑流：校验路径和旧内容，复制到独立临时文件，核对新旧摘要，原子提交。
func Publish(ctx context.Context, root, target, source, before, after string) error {
	return PublishRecorded(ctx, root, target, source, before, after, nil)
}

// PublishRecorded 职责：将同卷暂存文件的身份先写入恢复日志，再发布。使用：旧会话兼容及恢复。边界：登记失败不写目标。
func PublishRecorded(ctx context.Context, root, target, source, before, after string, record func(string) error) error {
	rel, err := Relative(root, target)
	if err != nil {
		return err
	}
	if after == "" || IsConfig(rel) && before != "" {
		return fmt.Errorf("拒绝覆盖已有配置或写入无校验值文件：%s", rel)
	}
	if err := fileops.EnsureSafeDirectory(root, filepath.Dir(target)); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".dsbox-mod-*.tmp")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Close(); err != nil {
		return err
	}
	if err := fileops.CopyFileWithContext(ctx, source, name, 0644); err != nil {
		return err
	}
	if err := CheckDigest(name, after); err != nil {
		return err
	}
	if record != nil {
		id, err := fileops.FileIdentity(name)
		if err != nil {
			return err
		}
		if err := record(id); err != nil {
			return err
		}
		current, err := fileops.FileIdentity(name)
		if err != nil || current != id {
			return fmt.Errorf("发布前暂存文件身份已变化：%s", rel)
		}
	}
	if err := ctx.Err(); err != nil {
		return fileops.ErrInstallCancelled
	}
	if err := checkChain(root, target); err != nil {
		return err
	}
	if err := CheckDigest(target, before); err != nil {
		return err
	}
	if err := CheckRoot(root); err != nil {
		return err
	}
	if err := CheckGameNotRunning(root); err != nil {
		return err
	}
	if before == "" {
		// 新文件以排他方式发布，尤其不能在验证与提交之间替换游戏刚写出的配置。
		return fileops.PublishNew(name, target)
	}
	return os.Rename(name, target)
}

// SamePublication 职责：核验同卷暂存对象与最终文件是否相同。使用：只在移动后发布登记前配合内容摘要使用。
// 边界：Windows 同名重建可沿用原目标创建时间，故此窗口核对卷号与含序列号的文件编号；完成登记后用完整标识。
func SamePublication(staged, actual string) bool {
	if staged == "" || actual == "" {
		return false
	}
	if staged == actual {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	a, b := strings.Split(staged, "-"), strings.Split(actual, "-")
	return len(a) == 3 && len(b) == 3 && a[0] != "" && strings.Trim(a[1], "0") != "" && a[0] == b[0] && a[1] == b[1]
}

// RemoveVerified 职责：只删除仍与登记摘要匹配的目标。使用：撤销本轮写入或移出旧版。边界：缺失可重入，未知摘要不删。
func RemoveVerified(root, target, hash string) error {
	if _, err := Relative(root, target); err != nil {
		return err
	}
	if hash == "" {
		return fmt.Errorf("缺少文件摘要，拒绝删除：%s", target)
	}
	current, err := Digest(target)
	if err != nil || current == "" {
		return err
	}
	if !strings.EqualFold(current, hash) {
		return fmt.Errorf("模组文件已被修改，拒绝删除：%s", target)
	}
	return os.Remove(target)
}
