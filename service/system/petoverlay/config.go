package petoverlay

// 文件职责：加载和保存宠物偏好及工具卡片快照。
// 使用：由协调循环串行调用，并在关闭时限时补写最后一份快照。
// 边界：使用 System 配置单元和当前 SQLite，不记录工具内容或原始错误。

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/system/petwindow"
	systemModel "DysonSphereBox/model/system"
)

// loadPreferences 职责：一次读取宠物依赖的本地设置；使用：启动及首次读取失败后的重试。
// 边界：只读取指定的 System 键，沿用 ConfigUnit 按最早记录取值的语义；查询失败时不按缺省值自动启动。
// 逻辑流：1. 用启动捕获的连接限时查询 => 2. 区分缺项与查询失败 => 3. 应用偏好和上次有效快照。
func (c *petOverlayController) loadPreferences() {
	p := &c.policy
	p.Size = systemConstant.PetSizeMedium
	p.Supported = c.window.supported()
	if !p.Supported || c.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 500*time.Millisecond)
	defer cancel()
	keys := []string{
		systemConstant.PetEnabledConfig, systemConstant.PetIndependentConfig, systemConstant.PetPassthroughConfig,
		systemConstant.PetSizeConfig, systemConstant.PetLargeConfig, systemConstant.PetSnapshotConfig, "PageAnimations",
	}
	var rows []systemModel.Config
	if c.configDB == nil || c.configDB.WithContext(ctx).Where(&systemModel.Config{Group: "System"}).
		Where("key IN ?", keys).Order("id").Find(&rows).Error != nil {
		c.configError = "读取悬浮宠物设置失败，稍后自动重试"
		c.loadRetryAt = time.Now().Add(3 * time.Second)
		return
	}
	values := make(map[string]string, len(keys))
	for _, row := range rows {
		if _, exists := values[row.Key]; !exists {
			values[row.Key] = row.Value
		}
	}
	c.loadRetryAt, c.configError = time.Time{}, ""
	p.Enabled = values[systemConstant.PetEnabledConfig] != "false"
	p.Independent = values[systemConstant.PetIndependentConfig] == "true"
	p.Passthrough = values[systemConstant.PetPassthroughConfig] == "true"
	// 新键即使为空或损坏也优先按中档回退，避免旧版开关重新覆盖用户设置。
	if size, exists := values[systemConstant.PetSizeConfig]; petwindow.ValidSize(size) {
		p.Size = size
	} else if !exists && values[systemConstant.PetLargeConfig] == "true" {
		p.Size = systemConstant.PetSizeLarge
	}
	p.requested = p.Enabled && p.Independent
	c.motion = values["PageAnimations"] != "false"
	c.snapshot = c.compactPetSnapshot(values[systemConstant.PetSnapshotConfig])
	c.savedSnapshot = c.snapshot
}

// setPreference 职责：校验并合并显式设置；使用：主窗、宠物和快捷键共用；边界：关闭功能或退出穿透要立即生效，持久化失败由协调循环补写。
func (c *petOverlayController) setPreference(action string, enabled bool) {
	p := &c.policy
	var key string
	var setting *bool
	switch action {
	case "enabled":
		key, setting = systemConstant.PetEnabledConfig, &p.Enabled
	case "independent":
		key, setting = systemConstant.PetIndependentConfig, &p.Independent
	case "passthrough":
		if enabled && p.ShortcutError != "" {
			return
		}
		key, setting = systemConstant.PetPassthroughConfig, &p.Passthrough
	default:
		return
	}
	if *setting == enabled {
		return
	}
	*setting = enabled
	c.queueSetting(key, strconv.FormatBool(enabled))
	switch action {
	case "enabled", "independent":
		p.requested = p.Enabled && p.Independent
		p.Hidden = false
		p.restoreUntil, p.retryRestore = time.Time{}, time.Time{}
		c.resetNativeRetry()
		c.restoreError = ""
		if !p.Enabled {
			// 关闭期间停止采样，再次启用要等待新的主窗状态。
			p.mainWindow = petMainWindowUnknown
			p.ShortcutError = ""
		}
	}
}

// queueSetting 职责：合并待保存的偏好；使用：布尔开关和球径档位完成校验后调用；边界：同一键只保留最新值，旧值不再重试。
func (c *petOverlayController) queueSetting(key, value string) {
	if c.pendingSettings == nil {
		c.pendingSettings = make(map[string]string)
	}
	c.pendingSettings[key] = value
	c.saveRetryAt = time.Time{}
}

// flushSettings 职责：逐键保存最新偏好；使用：本轮交互提交后和退出前；边界：只保留失败的键，新操作覆盖旧值。
func (c *petOverlayController) flushSettings(ctx context.Context) {
	if len(c.pendingSettings) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	for key, value := range c.pendingSettings {
		if c.configDB != nil && core.InitConfigUnit("System", key).SetWithDB(c.configDB.WithContext(ctx), value) == nil {
			delete(c.pendingSettings, key)
		}
	}
	if len(c.pendingSettings) != 0 {
		c.configError = "悬浮宠物设置暂未保存，稍后自动重试"
		c.saveRetryAt = time.Now().Add(3 * time.Second)
		return
	}
	c.saveRetryAt, c.configError = time.Time{}, ""
}

// compactPetSnapshot 职责：校验并压缩工具快照；使用：数据库读回和原生上报共用；边界：只接受受限的 UTF-8 JSON 对象。
func (*petOverlayController) compactPetSnapshot(raw string) string {
	if len(raw) > systemConstant.PetSnapshotMaxBytes || !utf8.ValidString(raw) {
		return ""
	}
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return ""
	}
	var compact bytes.Buffer
	if json.Compact(&compact, []byte(raw)) != nil {
		return ""
	}
	return compact.String()
}

// acceptSnapshot 职责：合并已校验的工具卡片快照；使用：收件后或退出时调用；边界：相同内容不触发写库，每秒至多正常写入一次。
func (c *petOverlayController) acceptSnapshot(snapshot string, now time.Time) {
	if snapshot == "" || snapshot == c.snapshot {
		return
	}
	c.snapshot = snapshot
	if c.snapshotDue.IsZero() {
		c.snapshotDue = now.Add(time.Second)
	}
}

// flushSnapshot 职责：写入最近快照；使用：合并周期到期或退出时调用；边界：出错保留内存快照，限频重试并在退出前补写。
func (c *petOverlayController) flushSnapshot(ctx context.Context) {
	c.snapshotDue = time.Time{}
	if c.savedSnapshot == c.snapshot {
		c.snapshotError = ""
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if c.configDB == nil || core.InitConfigUnit("System", systemConstant.PetSnapshotConfig).SetWithDB(c.configDB.WithContext(ctx), c.snapshot) != nil {
		c.snapshotDue = time.Now().Add(3 * time.Second)
		c.snapshotError = "保存悬浮宠物工具卡片失败"
		return
	}
	c.snapshotError = ""
	c.savedSnapshot = c.snapshot
}
