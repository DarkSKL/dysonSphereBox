package environment

// 文件职责：按完整目录预检、暂存并提交本机模组，保留同步所需的文件清单。
// 使用：环境服务准备好真实来源及最终目录名后调用，首次纳管也使用同一套复制规则。
// 边界：首次纳管忽略空目录树，不读取数据库，不向旧目录追加文件，不回收外部改动。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

// ModImportSource 职责：绑定一个来源与已经选定的一级目录名；使用：批量预检；边界：不再剥离目录或改名。
type ModImportSource struct {
	// Directory 保存解压、暂存或用户指定的实际来源目录。
	Directory string
	// Name 保留本机目录基名或调用方已经选定的市场名称。
	Name string
}

// NewModSyncSources 职责：筛出游戏 plugins 中从未入库、也没有同步证据的一级目录。
// 使用：首次同步预览和实际纳管共用；边界：跳过仅含目录的空壳，不覆盖已有库项，不以 plugins 子集重建多目录模组的完整清单。
func NewModSyncSources(gameRoot, libraryRoot string, managedDirs map[string]struct{}, trackedIDs map[string]bool) ([]ModImportSource, error) {
	entries, err := os.ReadDir(gameRoot)
	if err != nil {
		return nil, err
	}
	var sources []ModImportSource
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || isTemporaryEnvironmentDir(name) || IsInstallerManagedDir(managedDirs, name) ||
			trackedIDs[stableIDFromPath("mod", name)] {
			continue
		}
		if _, err := os.Lstat(filepath.Join(libraryRoot, name)); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		source := filepath.Join(gameRoot, name)
		hasFiles, err := hasModSyncFiles(source)
		if err != nil {
			return nil, err
		}
		if hasFiles {
			sources = append(sources, ModImportSource{Directory: source, Name: name})
		}
	}
	return sources, nil
}

// hasModSyncFiles 职责：轻量识别仅剩空子目录的同步候选。
// 使用：首次同步筛选目录。边界：遇到首个普通文件即停止，链接和读取异常不能伪装成空目录。
func hasModSyncFiles(root string) (bool, error) {
	found := false
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("模组包含链接或非普通文件: %s", path)
		}
		found = true
		return filepath.SkipAll
	})
	return found, err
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
	published bool
}

// readModTree 职责：逐项检查路径、文件类型和内容；使用：比较新旧包、批内同名包与回滚前的实际目录。
// 边界：包含空目录及配置文件，保留大小写，不跟随符号链接，不忽略读取失败。
func readModTree(root string) ([]modTreeEntry, error) {
	var tree []modTreeEntry
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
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
		item := modTreeEntry{relative: relative}
		if !entry.IsDir() {
			if !entry.Type().IsRegular() {
				return fmt.Errorf("模组包含链接或非普通文件: %s", path)
			}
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
	for _, source := range sources {
		name := source.Name
		if source.Directory == "" || !filepath.IsLocal(name) || filepath.Base(name) != name ||
			name == "." || strings.TrimRight(name, ". ") != name || isTemporaryEnvironmentDir(name) {
			return nil, fmt.Errorf("模组目录名或来源无效: %q", name)
		}
		target := filepath.Join(root, name)
		if !fileops.IsSubPath(root, target) || fileops.IsSubPath(source.Directory, root) {
			return nil, fmt.Errorf("模组来源与目标目录重叠或越界: %s", target)
		}
		tree, err := readModTree(source.Directory)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(name)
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
	}
	for _, entry := range plan.tree {
		source := filepath.Join(plan.source.Directory, entry.relative)
		if !plan.reuse {
			staged := filepath.Join(plan.stage, entry.relative)
			if entry.hash == "" {
				if err := os.Mkdir(staged, 0755); err != nil {
					return result, err
				}
				continue
			}
			info, err := os.Lstat(source)
			if err != nil || !info.Mode().IsRegular() {
				return result, fmt.Errorf("导入期间模组源文件发生变化: %s", source)
			}
			if err := copyFileContent(source, staged); err != nil {
				return result, err
			}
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
	identity, err := fileops.FileIdentity(path)
	if err != nil {
		return err
	}
	if identity != plan.identity {
		return fmt.Errorf("模组目录已被替换: %s", path)
	}
	tree, err := readModTree(path)
	if err != nil || !slices.Equal(tree, plan.tree) {
		return fmt.Errorf("模组内容已变化: %s", path)
	}
	return nil
}

// rollback 职责：只撤回本次发布且内容未变的目录；使用：后续包或索引写入失败时逆序调用。
// 边界：等待期间目录内的文件可能变化，撤回后再次校验，发现变化时原路放回并禁止清理。
func (plan *modDirectoryPlan) rollback() error {
	if err := plan.verifyPublished(plan.target); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("未回滚模组目录: %w", err)
	}
	if err := fileops.MoveNew(plan.target, plan.stage); err != nil {
		return fmt.Errorf("回滚模组目录失败: %w", err)
	}
	if err := plan.verifyPublished(plan.stage); err != nil {
		if restoreErr := fileops.MoveNew(plan.stage, plan.target); restoreErr != nil {
			return fmt.Errorf("回滚期间目录发生变化，已保留在 %s: %w", plan.stage, errors.Join(err, restoreErr))
		}
		return fmt.Errorf("回滚期间目录发生变化，已放回 %s: %w", plan.target, err)
	}
	plan.published = false
	return nil
}

// cleanupStage 职责：回收本批仍持有的暂存目录；使用：退出批处理时逐项清理；边界：发布后原位置被抢占时不得删除新对象。
func (plan *modDirectoryPlan) cleanupStage() error {
	if plan.published || plan.identity == "" {
		return nil
	}
	identity, err := fileops.FileIdentity(plan.stage)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || identity != plan.identity {
		return fmt.Errorf("模组暂存目录已变化，未清理: %s", plan.stage)
	}
	return os.RemoveAll(plan.stage)
}

// ImportModDirectories 职责：预检所有模组并按目录提交，失败时只回收本批新增且仍匹配的目标。
// 使用：调用方提供同卷暂存根及可选的索引写入回调；边界：回调必须自行保证数据库事务，不得在回调中修改目标文件。
// 逻辑流：1. 核对整批来源和库内重名 => 2. 暂存并验证所有新增包 => 3. 逐目录提交 => 4. 写索引，失败则逆序回收。
func ImportModDirectories(sources []ModImportSource, root, tempRoot string, finalize func([]ImportedModDirectory) error) (err error) {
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
	stage, err := os.MkdirTemp(tempRoot, ".dsbox-write-mod-")
	if err != nil {
		return err
	}
	// 只清理逐包复核过的目录，不能递归删除已被其他写入占用的原暂存位置。
	defer func() {
		for i := range plans {
			if cleanupErr := plans[i].cleanupStage(); cleanupErr != nil {
				err = errors.Join(err, cleanupErr)
			}
		}
		_ = os.Remove(stage)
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
	done := false
	defer func() {
		if !done {
			for i := len(plans) - 1; i >= 0; i-- {
				err = errors.Join(err, plans[i].rollback())
			}
		}
	}()
	for i := range plans {
		plan := &plans[i]
		if plan.reuse {
			continue
		}
		// 确认暂存目录仍是准备阶段创建的对象，移动过程中由 MoveNew 再次复核。
		identity, identityErr := fileops.FileIdentity(plan.stage)
		if identityErr != nil {
			return identityErr
		}
		if identity != plan.identity {
			return fmt.Errorf("暂存模组已被替换，停止导入: %s", plan.stage)
		}
		if err := fileops.MoveNew(plan.stage, plan.target); err != nil {
			return fmt.Errorf("提交模组目录失败: %w", err)
		}
		plan.published = true
	}
	if finalize != nil {
		if err := finalize(results); err != nil {
			return err
		}
	}
	done = true
	return nil
}
