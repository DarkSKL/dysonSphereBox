package domain

// 文件职责：读写稳定安装记录中的游戏根及未接管目标坐标。
// 使用：安装提交、同版和共享组件复用、框架卸载。
// 边界：只处理本机凭据文本，未接管坐标只供存在性检查。

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/packagecheck"
)

// installedReceipt 职责：保存安装成功时的 BepInEx 根；使用：稳定安装记录；边界：无根表示历史记录。
type installedReceipt struct {
	// Root 是安装时的绝对 BepInEx 根。
	Root string `json:"bepInExRoot,omitempty"`
}

// InstalledRoot 职责：读取稳定安装记录的根证据；使用：归属和框架清理；边界：旧记录无此字段时返回空根。
func InstalledRoot(raw []byte) (string, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return "", nil
	}
	var receipt installedReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return "", fmt.Errorf("读取已安装模组的游戏根记录：%w", err)
	}
	if receipt.Root == "" {
		return "", nil
	}
	return validateReceiptRoot(receipt.Root)
}

// InstallReceipt 职责：生成稳定安装的根证据；使用：安装登记写入；边界：新记录必须明确指定绝对 BepInEx 根。
func InstallReceipt(root string) ([]byte, error) {
	root, err := validateReceiptRoot(root)
	if err != nil {
		return nil, err
	}
	return json.Marshal(installedReceipt{Root: root})
}

// validateReceiptRoot 职责：检查并规范化安装根；使用：读写证据；边界：只接受名为 BepInEx 的绝对路径。
func validateReceiptRoot(root string) (string, error) {
	clean := filepath.Clean(root)
	if root != strings.TrimSpace(root) || !filepath.IsAbs(clean) || !strings.EqualFold(filepath.Base(clean), "BepInEx") {
		return "", fmt.Errorf("已安装模组的游戏根不是绝对 BepInEx 目录：%q", root)
	}
	return clean, nil
}

// UntrackedInstallPath 职责：将未接管的安装目标转换成 BepInEx 相对坐标；使用：稳定组件凭据写入；边界：只验证文本，不授予该文件的归属。
func UntrackedInstallPath(root, target string) (string, error) {
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsAbs(target) {
		return "", fmt.Errorf("未接管的安装目标不在游戏安装根下")
	}
	rel = filepath.ToSlash(rel)
	return rel, validateUntrackedInstallPath(rel)
}

// 职责：限制未接管坐标可指向的目录和路径格式；使用：组件凭据读写；边界：排除配置及不能安全解释的路径，不探测文件。
func validateUntrackedInstallPath(relative string) error {
	bucket, _, found := strings.Cut(relative, "/")
	if found && packagecheck.CheckRelativePath(relative) == nil {
		switch strings.ToLower(bucket) {
		case "plugins", "patchers", "monomod", "core":
			return nil
		}
	}
	return fmt.Errorf("未接管目标的相对路径无效")
}
