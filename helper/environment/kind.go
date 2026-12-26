package environment

// 文件职责：限定各类环境操作允许的资源范围。
// 使用：首次纳管、状态复核和同步冲突入口在创建操作前分别调用。
// 边界：只有预览和复核允许未知值回退全部，单项操作必须拒绝非法类型。

import (
	"fmt"
	"strings"
)

// PreviewKind 归一化首次同步预览类型。
// 职责：把前端传入的类型裁剪到受支持范围。
// 使用：PreviewInitialSync 调用。
// 边界：未知值回退 all，避免返回空预览。
func PreviewKind(kind string) string {
	switch normalized := strings.ToLower(strings.TrimSpace(kind)); normalized {
	case "mod", "blueprint", "save", "all":
		return normalized
	default:
		return "all"
	}
}

// ManagedStateKind 归一化托管状态复核范围。
// 职责：只允许 all、mod、blueprint 三种复核范围。
// 使用：RefreshManagedState 调用。
// 边界：未知值回退 all，避免误过滤。
func ManagedStateKind(kind string) string {
	switch normalized := strings.ToLower(strings.TrimSpace(kind)); normalized {
	case "mod", "blueprint", "all":
		return normalized
	default:
		return "all"
	}
}

// SyncRecordKind 归一化同步记录资源类型。
// 职责：限制冲突处理只作用于有 environment_synced_files 记录的 Mod 和蓝图。
// 使用：UpdateClientMirrorFromGame、RestoreGameFromClientMirror 和 UnlinkEnvironmentSyncRecord 调用。
// 边界：存档不进入客户端镜像同步表，传入 save 或未知值会返回错误。
func SyncRecordKind(kind string) (string, error) {
	normalizedKind := strings.ToLower(strings.TrimSpace(kind))
	switch normalizedKind {
	case "mod", "blueprint":
		return normalizedKind, nil
	default:
		return "", fmt.Errorf("不支持的同步记录类型: %s", kind)
	}
}
