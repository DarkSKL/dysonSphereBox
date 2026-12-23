package task

// 文件职责：检查任务记录中的冲突身份、目标根、路径和摘要形状。
// 使用：登记、暂停、继续冲突及按根清理。
// 边界：只核对快照证据和路径文本；服务确认当前游戏根之后检查实盘对象。

import (
	"encoding/hex"
	"errors"
	"path/filepath"
	"runtime"
	"strings"

	"DysonSphereBox/helper/modDependence/installer/contract"
)

// CheckRoot 职责：对照安装引擎实际选定的 BepInEx 根检查意图；使用：继续冲突后、复用确认和执行 Start 前；边界：历史无根时仍须证明所有确认路径在当前根内。
func (intent Intent) CheckRoot(root string) error {
	key, err := absoluteRootKey(root)
	if err != nil {
		return err
	}
	if intent.Root != "" && pathKey(intent.Root) != key {
		return errors.New("已配置的游戏目录与模组任务目标根不匹配")
	}
	intent.Root = root
	_, err = validateIntent(intent)
	return err
}

// pathKey 职责：规范比较路径；使用：根索引和逐文件决策查找；边界：只在 Windows 忽略大小写，不解析符号链接。
func pathKey(path string) string {
	path = filepath.Clean(strings.TrimSpace(path))
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// absoluteRootKey 职责：校验并生成根索引；使用：具备明确目标根的任务和按根卸载；边界：相对路径及空路径不能用于授权清理。
func absoluteRootKey(root string) (string, error) {
	key := pathKey(root)
	if !filepath.IsAbs(key) || !strings.EqualFold(filepath.Base(key), "BepInEx") {
		return "", errors.New("模组任务必须使用绝对 BepInEx 根目录")
	}
	return key, nil
}

// validateIntent 职责：验证冲突证据、目标根和确认决策对应关系；使用：任务写入和冲突读取；边界：旧记录可以没有根，禁止复用没有逐文件证据的确认。
func validateIntent(intent Intent) (string, error) {
	rootKey := ""
	if intent.Root != "" {
		var err error
		if rootKey, err = absoluteRootKey(intent.Root); err != nil {
			return "", err
		}
	}
	if intent.Conflict != nil {
		if err := validateEvidence(intent.Pack.Key, rootKey, *intent.Conflict); err != nil {
			return "", err
		}
	}
	confirmed := make(map[[2]string]struct{}, len(intent.ConfirmedFiles))
	for _, evidence := range intent.ConfirmedFiles {
		if err := validateEvidence(intent.Pack.Key, rootKey, evidence); err != nil {
			return "", err
		}
		key := [2]string{evidence.ComponentKey, pathKey(evidence.TargetPath)}
		if _, exists := confirmed[key]; exists {
			return "", errors.New("发现重复的安装冲突证据")
		}
		confirmed[key] = struct{}{}
	}
	for _, decision := range intent.Decisions {
		key := [2]string{decision.ComponentKey, pathKey(decision.TargetPath)}
		if _, exists := confirmed[key]; !exists ||
			(decision.Action != contract.InstallConflictActionOverwrite && decision.Action != contract.InstallConflictActionSkip) {
			return "", errors.New("安装冲突决策缺少匹配的文件证据")
		}
		delete(confirmed, key)
	}
	return rootKey, nil
}

// validateEvidence 职责：拒绝错包、越根的绝对目标及损坏摘要；使用：冲突及历史确认校验；边界：真实目标内容和符号链接仍由安装流程复核。
func validateEvidence(packageKey, root string, evidence contract.InstallConflictDTO) error {
	if (evidence.PackageKey != "" && evidence.PackageKey != packageKey) || strings.TrimSpace(evidence.ComponentKey) == "" ||
		!filepath.IsAbs(evidence.TargetPath) || !validDigest(evidence.IncomingSha256) || !validDigest(evidence.ExistingSha256) {
		return errors.New("安装冲突包含无效的包、路径或文件摘要")
	}
	if evidence.RelativePath != "" && !filepath.IsLocal(evidence.RelativePath) {
		return errors.New("安装冲突包含无效的相对路径")
	}
	if root != "" {
		target := pathKey(evidence.TargetPath)
		relative, err := filepath.Rel(root, target)
		if err != nil || relative == "." || !filepath.IsLocal(relative) {
			return errors.New("安装冲突目标不在当前 BepInEx 根内")
		}
		if path := evidence.RelativePath; path != "" && pathKey(path) != pathKey(relative) &&
			pathKey(path) != pathKey(filepath.Join(filepath.Base(root), relative)) {
			return errors.New("安装冲突的绝对与相对路径不一致")
		}
	}
	return nil
}

// checkConflictOverwrite 职责：拒绝已明确禁止或目标类型不适用的覆盖；使用：Continue 核对持久快照后、消费冲突前；边界：旧快照与当前物理归属仍由文件计划复核。
func checkConflictOverwrite(conflict contract.InstallConflictDTO) error {
	if conflict.OverwriteBlockedReason != "" {
		conflict.Message = conflict.OverwriteBlockedReason + "。请选择跳过或终止安装"
		return &ConflictError{Conflict: conflict}
	}
	switch contract.ConflictTargetKind(conflict) {
	case contract.ConflictTargetFile:
		return nil
	case contract.ConflictTargetDirectory:
		return errors.New("不能把目录覆盖为模组文件，请跳过或终止安装")
	default:
		return errors.New("冲突目标已缺失或类型无法确认，请跳过或终止安装")
	}
}

// validDigest 职责：验证非空摘要的 SHA-256 文本格式；使用：读写文件冲突；边界：允许目录冲突等 DTO 规定的空摘要。
func validDigest(digest string) bool {
	if digest == "" {
		return true
	}
	if len(digest) != 64 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}
