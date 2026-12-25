package environment

// 文件职责：按完整目录预检、暂存并提交本机模组，保留同步所需的文件清单。
// 使用：环境服务准备好真实来源及最终目录名后调用，首次纳管也使用同一套复制规则。
// 边界：首次纳管跳过经核验没有受支持载荷的目录，不读取数据库，不向旧目录追加文件，不回收外部改动。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	modtree "DysonSphereBox/helper/modDependence/engine/tree"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/installer/artifactlayout"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// modImportCopyPrefix 职责：标识只含源文件副本的暂存目录；使用：入库及中断清理；边界：正式发布后的目录回滚另用库内隔离区。
const modImportCopyPrefix = ".dsbox-write-mod-copy-"

// modInitialSyncStagePrefix 职责：标识可能保有唯一镜像的首次纳管暂存；使用：单包持久恢复；边界：非空时禁止通用导入清理。
const modInitialSyncStagePrefix = ".dsbox-write-mod-firstsync-"

// ModImportSource 职责：绑定一个来源与已经选定的一级目录名；使用：批量预检；边界：不再剥离目录或改名。
type ModImportSource struct {
	// Directory 保存解压、暂存或用户指定的实际来源目录。
	Directory string
	// Name 保留本机目录基名或调用方已经选定的市场名称。
	Name string
}

// NewModSyncSources 职责：筛出游戏 plugins 中未登记的一级目录。
// 使用：首次同步预览和实际纳管共用；边界：仅复用无登记且整包相同的已有镜像，单包检查异常留给执行报告。
func NewModSyncSources(gameRoot, libraryRoot string, managedDirs map[string]struct{}, trackedIDs map[string]bool) ([]ModImportSource, error) {
	entries, err := os.ReadDir(gameRoot)
	if err != nil {
		return nil, err
	}
	if err := checkLibraryRoot(libraryRoot); err != nil {
		return nil, err
	}
	var sources []ModImportSource
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || isTemporaryEnvironmentDir(name) || IsInstallerManagedDir(managedDirs, name) ||
			trackedIDs[stableIDFromPath("mod", name)] {
			continue
		}
		source := filepath.Join(gameRoot, name)
		mirror := filepath.Join(libraryRoot, name)
		info, err := os.Lstat(mirror)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if info != nil {
			if !info.IsDir() {
				continue
			}
			// 从判等清单筛选载荷，避免重新遍历游戏来源。
			gameTree, gameErr := readModTree(source)
			if gameErr == nil {
				if !modSyncTreeHasCandidate(name, gameTree) {
					continue
				}
				mirrorTree, mirrorErr := readModTree(mirror)
				if mirrorErr == nil && !slices.Equal(gameTree, mirrorTree) {
					continue
				}
			}
		} else if found, scanErr := hasModSyncFiles(source); !found && scanErr == nil {
			continue
		}
		// 单包异常交给执行时的预检或包检查，其他独立候选仍可纳管。
		sources = append(sources, ModImportSource{Directory: source, Name: name})
	}
	return sources, nil
}

// hasModSyncFiles 职责：轻量识别现有模组载荷或需要完整校验的线索；使用：没有旧镜像的首次纳管候选。
// 边界：命中后停止遍历，不读取文件正文；检查被跳过的普通文件能否打开，链接和路径异常继续交给执行报告。
func hasModSyncFiles(root string) (bool, error) {
	found := packagecheck.CheckFramework(filepath.Base(root), true) != nil
	hasFiles := false
	err := walkModTree(root, func(path, relative string, directory bool) error {
		hasFiles = hasFiles || !directory
		found = found || isModSyncCandidateEntry(relative, directory)
		if found && hasFiles {
			return filepath.SkipAll
		}
		if directory {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		return file.Close()
	})
	return found && hasFiles, err
}

// modSyncTreeHasCandidate 职责：从已有整包清单识别首次纳管候选；使用：同名镜像复用检查；边界：不再次访问游戏目录。
func modSyncTreeHasCandidate(name string, tree []modTreeEntry) bool {
	found := packagecheck.CheckFramework(name, true) != nil
	hasFiles := false
	for _, item := range tree {
		directory := item.hash == ""
		hasFiles = hasFiles || !directory
		found = found || isModSyncCandidateEntry(item.relative, directory)
		if found && hasFiles {
			return true
		}
	}
	return false
}

// isModSyncCandidateEntry 职责：判断单个路径是否需要纳管校验；使用：现场遍历和已有整包清单共用。
// 边界：沿用包落位规则，清单和框架痕迹交给实际执行核验；垃圾路径不提供载荷证据。
func isModSyncCandidateEntry(relative string, directory bool) bool {
	relative = filepath.ToSlash(relative)
	if packagecheck.IsGarbagePath(relative) {
		return false
	}
	if packagecheck.CheckFramework(relative, directory) != nil {
		return true
	}
	if directory {
		return false
	}
	if strings.EqualFold(filepath.Ext(relative), ".dll") || strings.EqualFold(filepath.Base(relative), "manifest.json") {
		return true
	}
	// 包体预检只剥离普通外层及 BepInEx，落位识别可直接使用原相对路径。
	bucket, _ := artifactlayout.ResolveLibraryEntry(relative)
	return isModPayloadBucket(bucket)
}

// ImportedModDirectory 职责：记录每个不同目标的完整结果；使用：提交索引或反向登记游戏文件；边界：复用目标不属于本次新增。
type ImportedModDirectory struct {
	// Name 是资源库一级目录名。
	Name string
	// Files 中的目标均指向最终资源库位置，不含暂存路径。
	Files []SyncedFilePlan
	// Created 标明目录是否由本批新建。
	Created bool
}

// ModImportPublication 职责：提供同卷移动前的发布凭据；使用：首次纳管持久登记；边界：只描述本轮新副本。
type ModImportPublication struct {
	// Source 保存用户本轮明确纳管的游戏目录。
	Source string `json:"source"`
	// Stage 保存暂存副本的原路径。
	Stage string `json:"stage"`
	// Target 保存移入资源库的目标路径。
	Target string `json:"target"`
	// WorkspaceID 保存暂存父目录创建时的身份。
	WorkspaceID string `json:"workspaceId"`
	// Entries 保存暂存副本的完整对象身份和内容。
	Entries []modtree.Entry `json:"entries"`
}

// ValidStage 职责：校验暂存坐标与首次纳管专用前缀；使用：持久凭据校验；边界：仅检查路径，身份另验。
func (publication ModImportPublication) ValidStage(root string) bool {
	parent := filepath.Dir(publication.Stage)
	return filepath.IsAbs(publication.Stage) && filepath.Clean(publication.Stage) == publication.Stage &&
		filepath.Dir(parent) == root && strings.HasPrefix(filepath.Base(parent), modInitialSyncStagePrefix) &&
		filepath.Base(publication.Stage) == filepath.Base(publication.Target)
}

// modTreeEntry 职责：记录按相对路径排序的目录树；使用：整包判等与回滚复核；边界：空哈希专指目录，空文件有独立哈希。
type modTreeEntry struct {
	relative string
	hash     string
	size     int64
}

// modDirectoryPlan 职责：保存预检快照及临时位置；使用：暂存、提交及撤销；边界：已存在的目录仅参与比对。
type modDirectoryPlan struct {
	source    ModImportSource
	target    string
	tree      []modTreeEntry
	reuse     bool
	stage     string
	identity  string
	evidence  []modtree.Entry
	published bool
	// recorded 表示预先落库的凭据已接管暂存和发布的回滚。
	recorded bool
}

// readModTree 职责：逐项检查路径、文件类型和内容；使用：比较新旧包、批内同名包与回滚前的实际目录。
// 边界：包含空目录及配置文件，保留大小写，不跟随符号链接，不忽略读取失败。
func readModTree(root string) ([]modTreeEntry, error) {
	var tree []modTreeEntry
	err := walkModTree(root, func(path, relative string, directory bool) error {
		item := modTreeEntry{relative: relative}
		if !directory {
			var err error
			item.hash, item.size, err = HashFile(path)
			if err != nil {
				return err
			}
		}
		tree = append(tree, item)
		return nil
	})
	return tree, err
}

// walkModTree 职责：校验并遍历普通模组树；使用：首次纳管候选与整包预检；边界：拒绝链接、冲突和不安全路径，由调用方决定是否读取正文。
func walkModTree(root string, visit func(path, relative string, directory bool) error) error {
	seen := make(map[string]bool)
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			if !entry.IsDir() {
				return fmt.Errorf("模组路径不是普通目录: %s", path)
			}
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(relative) {
			return fmt.Errorf("模组文件路径无效: %s", path)
		}
		key := strings.ToLower(relative)
		if seen[key] || strings.TrimRight(entry.Name(), " .") != entry.Name() || strings.ContainsAny(entry.Name(), ":/\\") {
			return fmt.Errorf("模组包含在 Windows 下冲突或无法使用的路径: %s", relative)
		}
		seen[key] = true
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return fmt.Errorf("模组包含链接或非普通文件: %s", path)
		}
		return visit(path, relative, entry.IsDir())
	})
}

// planModDirectories 职责：预检整批真实目录与批内重名；使用：写入任何资源库目录前调用。
// 边界：区分新增、完全相同和冲突，不能把旧版、多余文件或仅部分匹配的包合并。
func planModDirectories(sources []ModImportSource, root string) ([]modDirectoryPlan, error) {
	if len(sources) == 0 || root == "" {
		return nil, fmt.Errorf("没有可导入的 Mod 资源或目标目录为空")
	}
	if err := checkLibraryRoot(root); err != nil {
		return nil, err
	}
	plans := make([]modDirectoryPlan, 0, len(sources))
	seen := make(map[string]int)
	existing := make(map[string]string)
	ambiguous := make(map[string]bool)
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		key := strings.ToLower(entry.Name())
		if existing[key] != "" {
			ambiguous[key] = true
		}
		existing[key] = entry.Name()
	}
	for _, source := range sources {
		name := source.Name
		if source.Directory == "" || !filepath.IsLocal(name) || filepath.Base(name) != name ||
			name == "." || strings.TrimRight(name, ". ") != name || isTemporaryEnvironmentDir(name) {
			return nil, fmt.Errorf("模组目录名或来源无效: %q", name)
		}
		key := strings.ToLower(name)
		if ambiguous[key] {
			return nil, fmt.Errorf("模组库存在仅大小写不同的同名对象，请先更名：%s", name)
		}
		if actual := existing[key]; actual != "" {
			name = actual
			source.Name = actual
		}
		target := filepath.Join(root, name)
		if !fileops.IsSubPath(root, target) || fileops.IsSubPath(source.Directory, root) {
			return nil, fmt.Errorf("模组来源与目标目录重叠或越界: %s", target)
		}
		tree, err := readModTree(source.Directory)
		if err != nil {
			return nil, err
		}
		if index, ok := seen[key]; ok {
			if !slices.Equal(plans[index].tree, tree) {
				return nil, fmt.Errorf("所选模组中有同名不同内容的包，无法合并: %s", name)
			}
			continue
		}
		plan := modDirectoryPlan{source: source, target: target, tree: tree}
		if info, err := os.Lstat(target); err == nil {
			if !info.IsDir() {
				return nil, fmt.Errorf("模组目标已存在且不是普通目录: %s", target)
			}
			current, err := readModTree(target)
			if err != nil {
				return nil, err
			}
			if !slices.Equal(current, tree) {
				return nil, fmt.Errorf("同名模组已存在且内容不同，无法合并，请先核对版本: %s", name)
			}
			plan.reuse = true
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		seen[key] = len(plans)
		plans = append(plans, plan)
	}
	return plans, nil
}

// prepare 职责：按预检清单暂存新包并复核内容；使用：整批提交前准备最终路径证据。
// 边界：旧包只读，临时位置位于本次独占目录，任何复制或校验失败均不写最终位置。
func (plan *modDirectoryPlan) prepare(stageRoot string) (ImportedModDirectory, error) {
	result := ImportedModDirectory{Name: plan.source.Name, Created: !plan.reuse}
	if !plan.reuse {
		plan.stage = filepath.Join(stageRoot, plan.source.Name)
		if err := os.Mkdir(plan.stage, 0755); err != nil {
			return result, err
		}
		identity, err := fileops.FileIdentity(plan.stage)
		if err != nil {
			return result, err
		}
		plan.identity = identity
		plan.evidence = append(plan.evidence, modtree.Entry{Relative: ".", ID: identity, Dir: true})
	}
	for _, entry := range plan.tree {
		source := filepath.Join(plan.source.Directory, entry.relative)
		if !plan.reuse {
			staged := filepath.Join(plan.stage, entry.relative)
			if entry.hash == "" {
				if err := os.Mkdir(staged, 0755); err != nil {
					return result, err
				}
			} else if err := copyFileContent(source, staged); err != nil {
				return result, err
			}
			id, err := fileops.FileIdentity(staged)
			if err != nil {
				return result, err
			}
			plan.evidence = append(plan.evidence, modtree.Entry{Relative: entry.relative, ID: id, Dir: entry.hash == "", Digest: entry.hash})
		}
		if entry.hash != "" {
			result.Files = append(result.Files, SyncedFilePlan{
				SourcePath:   source,
				TargetPath:   filepath.Join(plan.target, entry.relative),
				RelativePath: filepath.ToSlash(entry.relative),
				SHA256:       entry.hash,
				FileSize:     entry.size,
			})
		}
	}
	path := plan.stage
	if plan.reuse {
		path = plan.target
	}
	tree, err := readModTree(path)
	if err != nil {
		return result, err
	}
	if !slices.Equal(tree, plan.tree) {
		return result, fmt.Errorf("导入期间模组内容发生变化，请重试: %s", plan.source.Name)
	}
	return result, nil
}

// verifyPublished 职责：复核已发布目录的身份和完整清单；使用：撤回前及解除占用后再检查；边界：不能按同名目录推定归属。
func (plan *modDirectoryPlan) verifyPublished(path string) error {
	_, err := modtree.Verify(context.Background(), path, plan.evidence, false)
	return err
}

// rollback 职责：只撤回本次发布且内容未变的目录；使用：后续包或索引写入失败时逆序调用。
// 边界：等待期间目录内的文件可能变化，撤回后再次校验，发现变化时原路放回并禁止清理。
func (plan *modDirectoryPlan) rollback() error {
	if !plan.published {
		return nil
	}
	if _, err := os.Lstat(plan.target); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if err := plan.verifyPublished(plan.target); err != nil {
		return fmt.Errorf("未回滚模组目录: %w", err)
	}
	// 发布后可能已有外部修改，移出的副本不能落进启动时可整树清理的导入临时区。
	quarantine, err := os.MkdirTemp(filepath.Dir(plan.target), ".dsbox-write-mod-rollback-")
	if err != nil {
		return err
	}
	defer os.Remove(quarantine)
	staged := filepath.Join(quarantine, filepath.Base(plan.target))
	if err := fileops.MoveNew(plan.target, staged); err != nil {
		return fmt.Errorf("回滚模组目录失败: %w", err)
	}
	if err := plan.verifyPublished(staged); err != nil {
		if restoreErr := fileops.MoveNew(staged, plan.target); restoreErr != nil {
			return fmt.Errorf("回滚期间目录发生变化，已保留在 %s: %w", staged, errors.Join(err, restoreErr))
		}
		return fmt.Errorf("回滚期间目录发生变化，已放回 %s: %w", plan.target, err)
	}
	plan.published = false
	if err := modtree.RemoveVerified(staged, plan.evidence); err != nil {
		return fmt.Errorf("未能安全清理模组回滚副本，已保留在 %s: %w", staged, err)
	}
	return nil
}

// cleanupStage 职责：回收本批仍持有的暂存目录；使用：退出批处理时逐项清理；边界：发布后原位置被抢占时不得删除新对象。
func (plan *modDirectoryPlan) cleanupStage() error {
	if plan.published || plan.recorded || plan.identity == "" {
		return nil
	}
	if err := modtree.RemoveVerified(plan.stage, plan.evidence); err != nil {
		return fmt.Errorf("模组暂存未能安全清理 %s: %w", plan.stage, err)
	}
	return nil
}

// ImportModDirectories 职责：预检所有模组并按目录提交，失败时只回收本批新增且仍匹配的目标。
// 使用：调用方提供同卷暂存根及可选的索引写入回调；边界：回调必须自行保证数据库事务，不得在回调中修改目标文件。
// 逻辑流：1. 核对整批来源和库内重名 => 2. 暂存并验证所有新增包 => 3. 逐目录提交 => 4. 写索引，失败则逆序回收。
func ImportModDirectories(sources []ModImportSource, root, tempRoot string, finalize func([]ImportedModDirectory) error) error {
	return importModDirectories(sources, root, tempRoot, nil, finalize)
}

// ImportModDirectoryWithRecovery 职责：复用批量导入的暂存和发布；使用：首次纳管逐包调用。
// 边界：尝试登记后由调用者校验发布结果并负责恢复；复用旧包时不登记、不移盘。
func ImportModDirectoryWithRecovery(source ModImportSource, root, tempRoot string, record func(ModImportPublication) error, finalize func([]ImportedModDirectory) error) error {
	return importModDirectories([]ModImportSource{source}, root, tempRoot, record, finalize)
}

// importModDirectories 职责：实现同一套整包预检和不覆盖发布；使用：手工导入与首次纳管；边界：持久登记接管后停止内存回滚。
func importModDirectories(sources []ModImportSource, root, tempRoot string, record func(ModImportPublication) error, finalize func([]ImportedModDirectory) error) (err error) {
	plans, err := planModDirectories(sources, root)
	if err != nil {
		return err
	}
	if tempRoot == "" {
		return fmt.Errorf("模组暂存目录为空")
	}
	if err := fileops.EnsureSafeDirectory(tempRoot, tempRoot); err != nil {
		return err
	}
	prefix := modImportCopyPrefix
	if record != nil {
		prefix = modInitialSyncStagePrefix
	}
	stage, err := os.MkdirTemp(tempRoot, prefix)
	if err != nil {
		return err
	}
	stageID, err := fileops.FileIdentity(stage)
	if err != nil {
		return err
	}
	done := false
	recorded := false
	// 只清理逐包复核过的目录，不能递归删除已被其他写入占用的原暂存位置。
	defer func() {
		for i := range plans {
			if cleanupErr := plans[i].cleanupStage(); cleanupErr != nil {
				err = errors.Join(err, cleanupErr)
			}
		}
		if recorded && !done {
			return
		}
		emptyStage := []modtree.Entry{{Relative: ".", ID: stageID, Dir: true}}
		if cleanupErr := modtree.RemoveVerified(stage, emptyStage); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("本次模组暂存位置已保留 %s: %w", stage, cleanupErr))
		}
	}()
	results := make([]ImportedModDirectory, len(plans))
	for i := range plans {
		results[i], err = plans[i].prepare(stage)
		if err != nil {
			return err
		}
	}
	if err := fileops.EnsureSafeDirectory(root, root); err != nil {
		return err
	}
	defer func() {
		if !done {
			for i := len(plans) - 1; i >= 0; i-- {
				if !plans[i].recorded {
					err = errors.Join(err, plans[i].rollback())
				}
			}
		}
	}()
	for i := range plans {
		plan := &plans[i]
		if plan.reuse {
			continue
		}
		if record != nil {
			// 登记失败也可能恰逢原件变化或事务提交结果未知，完整暂存交由恢复处理。
			plan.recorded, recorded = true, true
			if err := record(ModImportPublication{Source: plan.source.Directory, Stage: plan.stage,
				Target: plan.target, WorkspaceID: stageID, Entries: plan.evidence}); err != nil {
				return fmt.Errorf("首次纳管发布凭据未确认，已保留暂存 %s: %w", plan.stage, err)
			}
		}
		if err := plan.verifyPublished(plan.stage); err != nil {
			return fmt.Errorf("暂存模组已变化，停止导入: %w", err)
		}
		if err := fileops.MoveNew(plan.stage, plan.target); err != nil {
			return fmt.Errorf("提交模组目录失败: %w", err)
		}
		plan.published = true
		if !plan.recorded {
			if err := plan.verifyPublished(plan.target); err != nil {
				return fmt.Errorf("发布后模组已变化，停止导入: %w", err)
			}
		}
	}
	if finalize != nil {
		if err := finalize(results); err != nil {
			return err
		}
	}
	done = true
	return nil
}
