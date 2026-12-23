package gamepath

// 文件职责：封装戴森球计划游戏目录的配置读取、归一化与可执行文件校验规则。
// 使用：BepInEx 安装器、无头服务器准备流程和 Mod 安装器在接触游戏目录前调用。
// 边界：只以 DSPGAME.exe 识别游戏目录，不负责写入配置、安装文件或修复目录内容。

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"DysonSphereBox/core"
	systemModel "DysonSphereBox/model/system"
	"DysonSphereBox/utils"
	"DysonSphereBox/utils/dysonsphere"
	"gorm.io/gorm"
)

// ErrGameDirNotConfigured 职责：标记未配置有效游戏目录；使用：调用方可按 errors.Is 进入配置引导；边界：不表示配置读取失败。
var ErrGameDirNotConfigured = errors.New("GameStartFilePath is not configured or invalid")

// GetConfiguredGameDir 从全局配置读取并校验戴森球计划游戏目录。
// 职责：读取 GameStartFilePath 配置，并归一化为真实包含 DSPGAME.exe 的游戏目录。
// 使用：安装、卸载、开服准备等后端流程需要当前游戏目录时调用。
// 边界：配置缺失或 DSPGAME.exe 不存在时返回错误；不要求目录名或其它游戏子目录匹配。
func GetConfiguredGameDir() (string, error) {
	return configuredGameDir(core.GLOBAL.DB)
}

// VerifyInTransaction 职责：在提交事务内核对当前配置与预检游戏目录；使用：有游戏文件写入或登记变更的事务起始处；边界：gameDir 是绝对游戏目录，传入的事务用于本次查询。
func VerifyInTransaction(tx *gorm.DB, gameDir string) error {
	current, err := configuredGameDir(tx)
	if err != nil {
		return err
	}
	if filepath.IsAbs(gameDir) && filepath.IsAbs(current) {
		gameDir = filepath.Clean(gameDir)
		if current == gameDir || runtime.GOOS == "windows" && strings.EqualFold(current, gameDir) {
			return nil
		}
	}
	return fmt.Errorf("游戏目录已变化，已保留原安装记录，请切回原目录再操作")
}

// configuredGameDir 职责：按实际配置键读取并归一化游戏目录；使用：普通查询和事务内核对共用；边界：只使用调用方提供的数据库句柄。
func configuredGameDir(db *gorm.DB) (string, error) {
	configure := core.GLOBAL.Configure
	if configure == nil || configure.GameStartFilePath == nil || db == nil {
		return "", fmt.Errorf("configure is not initialized")
	}
	key := configure.GameStartFilePath
	if key.Group == "" || key.Key == "" {
		return "", fmt.Errorf("游戏目录配置键无效")
	}
	var config systemModel.Config
	result := db.Where(&systemModel.Config{Group: key.Group, Key: key.Key}).Order("id").Limit(1).Find(&config)
	if result.Error != nil {
		return "", fmt.Errorf("get config %s.%s: %w", key.Group, key.Key, result.Error)
	}
	gameDir := dysonsphere.NormalizeDir(config.Value)
	if !filepath.IsAbs(gameDir) {
		return "", ErrGameDirNotConfigured
	}
	return gameDir, nil
}

// AssertDysonSphereGameDir 校验目录是否包含戴森球计划可执行文件。
// 职责：确认目标目录中存在普通文件 DSPGAME.exe。
// 使用：调用方在写入 BepInEx、无头服务器配置或 Mod 文件前调用。
// 边界：只以 DSPGAME.exe 作为路径身份目标，不校验目录名、Steam、版本、其它子目录或权限。
func AssertDysonSphereGameDir(gameDir string) error {
	gameDir = utils.CleanPath(gameDir)
	if gameDir == "" || !utils.FileExists(filepath.Join(gameDir, dysonsphere.ExeName)) {
		return fmt.Errorf("game directory does not contain %s", dysonsphere.ExeName)
	}

	return nil
}
