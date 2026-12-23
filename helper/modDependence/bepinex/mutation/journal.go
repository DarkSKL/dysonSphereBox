package mutation

// 文件职责：登记 BepInEx 文件变更及数据库提交的恢复证据。
// 使用：安装、修复与卸载在共同的模组写锁内调用，应用启动时先恢复框架证据。
// 边界：只接受框架白名单中的游戏相对路径，实际记录清理由服务层提供事务回调。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/engine/legacy"
	"DysonSphereBox/helper/modDependence/engine/paths"
	"DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/gamepath"
	"DysonSphereBox/helper/modDependence/modownership"
	environment "DysonSphereBox/model/environment"
	"DysonSphereBox/utils/dysonsphere"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// 恢复记录常量职责：区分框架暂存与环境业务记录。使用：只按本操作名和状态查询；边界：不使用来源切换的 pending 或 held 状态。
const (
	operation = "bepinex_framework_mutation"
	pending   = "framework_pending"
	committed = "framework_committed"
	stageStem = ".dsbox-bepinex-"
)

// Change 职责：描述游戏根内的一个框架写入或移除；使用：安装和卸载生成无重叠计划；边界：Source 为空表示移除，有内容时从源复制到同卷暂存。
type Change struct {
	// RelativePath 职责：确定白名单以内的目标；使用：预检、提交和重启恢复；边界：不接受绝对或上跳路径。
	RelativePath string
	// Source 职责：指定准备好的新文件或目录；使用：事务前在游戏同卷备份区准备新对象；边界：不从游戏中移动源。
	Source string
	// ExpectedDigest 职责：固定派生写入依赖的原文件摘要；使用：Doorstop 原地修复；边界：空值指目标应不存在，nil 表示无需额外核对。
	ExpectedDigest *string
}

// journal 职责：保留恢复所需的路径、对象身份和同卷目录；使用：SQLite 操作证据；边界：只从已验证身份的当前对象恢复或清理。
type journal struct {
	GameDir string `json:"gameDir"`
	GameID  string `json:"gameId"`
	Stage   string `json:"stage"`
	StageID string `json:"stageId"`
	Moves   []move `json:"moves"`
	id      uint
	state   string
	// problem 职责：保留记录解析或校验错误；使用：按根隔离损坏记录；边界：有错误的记录永远不驱动磁盘变更。
	problem error
}

// move 职责：记录单个目标切换前后的树证据；使用：重启后判断移入、移出和已回滚状态；边界：文件副本由固定序号定位。
type move struct {
	Target string       `json:"target"`
	Before []tree.Entry `json:"before,omitempty"`
	After  []tree.Entry `json:"after,omitempty"`
}

// CheckAvailable 职责：核验指定游戏根可以开始框架操作；使用：安装确认或卸载前；边界：同根恢复记录和不能判明根的损坏记录阻止写入。
func CheckAvailable(db *gorm.DB, gameDir string) error {
	if err := CheckPending(db, gameDir); err != nil {
		return err
	}
	if _, err := gameIdentity(gameDir); err != nil {
		return err
	}
	return checkFrameworkPaths(gameDir)
}

// CheckPending 职责：判断恢复证据是否覆盖指定游戏根；使用：框架入口和恢复编排；边界：仅查数据库，不访问日志指向的目录。
func CheckPending(db *gorm.DB, gameDir string) error {
	logs, err := readJournals(db)
	if err != nil {
		return err
	}
	for _, log := range logs {
		if !validGameDir(gameDir) || log.GameDir == "" || rootsOverlap(log.GameDir, gameDir) {
			if log.problem != nil {
				return fmt.Errorf("BepInEx 恢复记录 %d 无效，已保留备份：%w", log.id, log.problem)
			}
			return fmt.Errorf("游戏目录有未完成的 BepInEx 操作（记录 %d），请恢复原目录并关闭游戏后重新进入资源页", log.id)
		}
	}
	return nil
}

// CheckReady 职责：拒绝在框架、旧安装记录或来源文件恢复未完成时写入；使用：框架变更和开服环境准备；边界：沿用归属层的统一恢复检查。
func CheckReady(db *gorm.DB, gameDir string) error {
	if err := CheckAvailable(db, gameDir); err != nil {
		return err
	}
	if err := legacy.CheckReady(db); err != nil {
		return err
	}
	_, err := modownership.Load(db, filepath.Join(gameDir, "BepInEx"))
	return err
}

// Run 职责：暂存框架变更并将数据库清理与完成标记在同一事务提交。
// 使用：调用方持模组写锁，verify 复核写入后的业务状态，apply 修改关联业务记录。
// 边界：空变更仅用于有回调的登记清理；提交失败按暂存记录恢复原文件，返回值指示业务事务是否已提交。
// 逻辑流：校验并准备同卷暂存 => 登记证据 => 移动文件 => 提交数据库 => 清理自己的暂存。
func Run(ctx context.Context, db *gorm.DB, gameDir string, changes []Change, verify func() error, apply func(*gorm.DB) error) (bool, error) {
	if len(changes) == 0 && apply == nil {
		return false, errors.New("框架操作缺少文件变更或登记清理")
	}
	if err := CheckReady(db, gameDir); err != nil {
		return false, err
	}
	if err := checkWritable(gameDir, true); err != nil {
		return false, err
	}
	log, err := prepare(ctx, gameDir, changes)
	if err != nil {
		return false, err
	}
	if err := log.register(db); err != nil {
		// 登记前未移动游戏文件，可以回收只用于发布的新副本。
		return false, errors.Join(err, log.discardPrepared())
	}
	if err := log.publish(ctx); err != nil {
		return false, fileops.WithRollback(err, log.rollback(db))
	}
	if verify != nil {
		if err := verify(); err != nil {
			return false, fileops.WithRollback(err, log.rollback(db))
		}
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if ctx.Err() != nil {
			return fileops.ErrInstallCancelled
		}
		if err := checkWritable(gameDir, false); err != nil {
			return err
		}
		if err := gamepath.VerifyInTransaction(tx, gameDir); err != nil {
			return err
		}
		if err := log.checkStage(false); err != nil {
			return err
		}
		if apply != nil {
			if err := apply(tx); err != nil {
				return err
			}
		}
		updated := tx.Model(&environment.EnvOperation{}).Where("id = ? AND operation = ? AND status = ?", log.id, operation, pending).Update("status", committed)
		if updated.Error == nil && updated.RowsAffected != 1 {
			return errors.New("BepInEx 恢复记录已变化，无法提交")
		}
		return updated.Error
	})
	if err != nil {
		var record environment.EnvOperation
		if readErr := db.Select("status").Where("id = ? AND operation = ?", log.id, operation).Take(&record).Error; readErr != nil {
			return false, errors.Join(err, fmt.Errorf("无法判定框架事务是否已提交，已保留恢复证据: %w", readErr))
		}
		if record.Status != committed {
			return false, fileops.WithRollback(err, log.rollback(db))
		}
	}
	log.state = committed
	return true, errors.Join(err, log.finish(db))
}

// Recover 职责：回滚当前游戏根内未提交的框架变更，并清理已提交的暂存；使用：旧会话和模组恢复之前；边界：切根时只报告记录范围，保留原根现场。
// 逻辑流：1. 读取日志及可证明的根 => 2. 获取当前配置 => 3. 独立报告其它根和损坏记录 => 4. 依次恢复当前根的安全记录。
func Recover(db *gorm.DB) error {
	logs, err := readJournals(db)
	if err != nil || len(logs) == 0 {
		return err
	}

	current, currentErr := gamepath.GetConfiguredGameDir()
	var failures []error
	var unknownScope uint
	for _, log := range logs {
		if log.GameDir == "" {
			unknownScope = log.id
		}
	}
	var newerFailed uint
	for _, log := range logs {
		err := log.problem
		switch {
		case err != nil:
		case currentErr != nil:
			err = fmt.Errorf("请重新选择原游戏目录 %s：%w", log.GameDir, currentErr)
		case !paths.Equal(log.GameDir, current):
			err = fmt.Errorf("游戏目录已切换，请切回 %s 并重新进入资源页", log.GameDir)
		case unknownScope != 0:
			err = fmt.Errorf("恢复记录 %d 的范围不明，已保留当前根的恢复现场", unknownScope)
		case newerFailed != 0:
			err = fmt.Errorf("请先处理同游戏目录的较新恢复记录 %d", newerFailed)
		case log.state == pending:
			err = log.rollback(db)
		default:
			err = log.finish(db)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("BepInEx 操作 %d 恢复失败，已保留未释放的备份：%w", log.id, err))
			if currentErr == nil && log.GameDir != "" && rootsOverlap(current, log.GameDir) {
				newerFailed = log.id
			}
		}
	}
	return errors.Join(failures...)
}

// validGameDir 职责：判断硬盘访问前能否识别日志的目录范围；使用：门禁和解析；边界：无需读取或解析该目录的物理对象。
func validGameDir(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path
}

// rootsOverlap 职责：识别可能覆盖同一对象的目录范围；使用：未完成日志门禁；边界：包含关系也视为可能重叠。
func rootsOverlap(left, right string) bool {
	return fileops.IsSubPath(left, right) || fileops.IsSubPath(right, left)
}

// register 职责：在触碰游戏文件前保存恢复证据；使用：同卷暂存完成后；边界：记录失败时不执行任何游戏文件移动。
func (log *journal) register(db *gorm.DB) error {
	raw, err := json.Marshal(log)
	if err != nil {
		return err
	}
	record := environment.EnvOperation{Operation: operation, Kind: "bepinex", ItemID: log.GameDir, Status: pending,
		Message: "BepInEx 文件变更待提交", DetailJSON: datatypes.JSON(raw)}
	if err := db.Create(&record).Error; err != nil {
		return err
	}
	log.id, log.state = record.ID, pending
	return nil
}

// readJournals 职责：读取每条框架日志及独立根凭据；使用：框架门禁和恢复；边界：损坏记录保留原编号，未知或矛盾的根作为全局保护。
func readJournals(db *gorm.DB) ([]*journal, error) {
	if db == nil {
		return nil, errors.New("BepInEx 操作需要已初始化的数据库")
	}
	var records []environment.EnvOperation
	if err := db.Where("operation = ?", operation).Order("id DESC").Find(&records).Error; err != nil {
		return nil, err
	}
	logs := make([]*journal, 0, len(records))
	for _, record := range records {
		log := &journal{id: record.ID, state: record.Status}
		root, ambiguous := recordedGameDir(record.DetailJSON)
		err := json.Unmarshal(record.DetailJSON, log)
		log.GameDir = root
		if err != nil {
			log.problem = errors.New("框架恢复清单无法读取，请核对原始记录")
		} else if record.Kind != "bepinex" || (log.state != pending && log.state != committed) {
			log.problem = errors.New("框架恢复记录的类型或提交状态无效")
		} else {
			log.problem = log.validate()
		}
		if ambiguous {
			log.GameDir = ""
			log.problem = errors.New("框架恢复记录的游戏目录凭据不一致")
			logs = append(logs, log)
			continue
		}
		if record.ItemID != "" {
			switch {
			case !validGameDir(record.ItemID) || (log.GameDir != "" && !paths.Equal(log.GameDir, record.ItemID)):
				log.GameDir = ""
				log.problem = errors.New("框架恢复记录的游戏目录凭据不一致")
			case log.problem != nil:
				log.GameDir = record.ItemID
			}
		}
		if !validGameDir(log.GameDir) {
			log.GameDir = ""
			if log.problem == nil {
				log.problem = errors.New("框架恢复记录缺少可识别的游戏目录")
			}
		}
		logs = append(logs, log)
	}
	return logs, nil
}

// recordedGameDir 职责：从旧日志单独读取可用的游戏目录；使用：解析文件证据可能已损坏的记录；边界：重复或矛盾目录声明视为范围不明。
func recordedGameDir(raw datatypes.JSON) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return "", false
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	if _, err := decoder.Token(); err != nil {
		return "", false
	}
	var root string
	var seen bool
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return "", false
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return "", false
		}
		if !strings.EqualFold(key.(string), "gameDir") {
			continue
		}
		if seen {
			return "", true
		}
		seen = true
		_ = json.Unmarshal(value, &root)
	}
	return root, false
}

// validate 职责：核对同卷暂存名和全部目标白名单；使用：登记前及历史记录读取；边界：阻止路径穿越、覆盖交叉计划和无证据移动。
func (log *journal) validate() error {
	if !validGameDir(log.GameDir) || log.GameID == "" || log.StageID == "" || !filepath.IsLocal(log.Stage) ||
		filepath.Base(log.Stage) != log.Stage || !strings.HasPrefix(log.Stage, stageStem) || log.Moves == nil {
		return errors.New("框架操作没有完整的目标或暂存身份")
	}
	seen := map[string]bool{}
	for _, move := range log.Moves {
		if !allowedTarget(move.Target) || (len(move.Before) == 0 && len(move.After) == 0) ||
			!tree.Valid(move.Before) || !tree.Valid(move.After) {
			return errors.New("框架操作包含无效的目标或对象证据")
		}
		key := strings.ToLower(filepath.ToSlash(filepath.Clean(move.Target)))
		for prior := range seen {
			if key == prior || strings.HasPrefix(key, prior+"/") || strings.HasPrefix(prior, key+"/") {
				return errors.New("框架操作包含重叠的目标")
			}
		}
		seen[key] = true
	}
	return nil
}

// allowedTarget 职责：限定框架管理路径；使用：写入计划和恢复证据校验；边界：不包含 changelog.txt、普通模组配置或游戏文件。
func allowedTarget(rel string) bool {
	if !filepath.IsLocal(rel) || rel != filepath.Clean(rel) {
		return false
	}
	key := strings.ToLower(filepath.ToSlash(rel))
	return key == "bepinex" || key == "bepinex/core" || strings.HasPrefix(key, "bepinex/core/") ||
		key == "winhttp.dll" || key == "doorstop_config.ini" || key == ".doorstop_version"
}

// gameIdentity 职责：核验普通游戏目录及路径链；使用：操作前和启动恢复；边界：不跟随目录链接或读取游戏程序内容。
func gameIdentity(gameDir string) (string, error) {
	if !filepath.IsAbs(gameDir) {
		return "", errors.New("BepInEx 操作需要绝对游戏目录")
	}
	real, err := filepath.EvalSymlinks(gameDir)
	if err != nil {
		return "", err
	}
	if !paths.Equal(real, gameDir) {
		return "", errors.New("游戏路径经过链接或重解析点")
	}
	if err := gamepath.AssertDysonSphereGameDir(gameDir); err != nil {
		return "", err
	}
	if _, err := fileops.FileIdentity(filepath.Join(gameDir, dysonsphere.ExeName)); err != nil {
		return "", err
	}
	return fileops.FileIdentity(gameDir)
}

// checkFrameworkPaths 职责：验证框架入口和父目录均为普通对象；使用：安装跳过和实际变更前；边界：尚未安装时允许路径缺失，不读取链接目标。
func checkFrameworkPaths(gameDir string) error {
	for _, rel := range []string{"BepInEx", filepath.Join("BepInEx", "core"), filepath.Join("BepInEx", "core", "BepInEx.dll"),
		filepath.Join("BepInEx", "core", "BepInEx.Preloader.dll"), "winhttp.dll", "doorstop_config.ini", ".doorstop_version"} {
		path := filepath.Join(gameDir, rel)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := fileops.FileIdentity(path); err != nil {
			return err
		}
		wantDir := rel == "BepInEx" || rel == filepath.Join("BepInEx", "core")
		if info.IsDir() != wantDir {
			return fmt.Errorf("框架路径类型异常: %s", path)
		}
	}
	return nil
}

// CheckCurrentGame 职责：核对操作仍指向当前配置，且游戏和联机进程未占用；使用：实际文件发布前；边界：实际恢复额外验证日志内的原目录和对象身份。
func CheckCurrentGame(gameDir string) error { return checkWritable(gameDir, true) }

// CheckSelectedGame 职责：确认指定目录与生效配置一致；使用：有固定目标的框架安装入口；边界：只验证选择，允许在游戏运行时确认已就绪框架。
func CheckSelectedGame(gameDir string) error {
	current, err := gamepath.GetConfiguredGameDir()
	if err != nil {
		return err
	}
	if !paths.Equal(current, gameDir) {
		return errors.New("游戏目录已变化，请切回原目录并重新进入资源页")
	}
	return nil
}

// checkWritable 职责：检查已选根和进程占用；使用：框架实际修改前；边界：事务回调内不重复读取全局 DB。
func checkWritable(gameDir string, checkCurrent bool) error {
	if checkCurrent {
		if err := CheckSelectedGame(gameDir); err != nil {
			return err
		}
	}
	return modownership.CheckGameNotRunning(filepath.Join(gameDir, "BepInEx"))
}
