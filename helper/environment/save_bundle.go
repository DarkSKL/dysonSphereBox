package environment

// 文件职责：定位并成组处理 .dsv 存档和同目录同名 .server 联机附加数据。
// 使用：环境服务导入、导出、重命名和快照删除时调用。
// 边界：不处理 .moddsv 等其它文件，不访问数据库或决定操作日志；失败时回滚本次已完成的文件。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"DysonSphereBox/helper/modDependence/fileops"
)

// SaveBundlePaths 返回主存档和存在的联机附加文件。
// 职责：校验 .dsv 普通文件并在同目录按大小写不敏感的名称寻找 .server。
// 使用：存档成组复制、移动及导入调用。
// 边界：附加文件不存在时只返回主文件；不跟随符号链接，不把独立 .server 当作存档。
func SaveBundlePaths(sourcePath string) ([]string, error) {
	sourcePath = filepath.Clean(sourcePath)
	if !strings.EqualFold(filepath.Ext(sourcePath), ".dsv") {
		return nil, fmt.Errorf("只支持 .dsv 存档文件: %s", sourcePath)
	}
	info, err := os.Lstat(sourcePath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("存档不是普通文件: %s", sourcePath)
	}
	paths := []string{sourcePath}
	entries, err := os.ReadDir(filepath.Dir(sourcePath))
	if err != nil {
		return nil, err
	}
	companionName := strings.TrimSuffix(filepath.Base(sourcePath), filepath.Ext(sourcePath)) + ".server"
	for _, entry := range entries {
		if !strings.EqualFold(entry.Name(), companionName) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("联机附加数据不是普通文件: %s", entry.Name())
		}
		paths = append(paths, filepath.Join(filepath.Dir(sourcePath), entry.Name()))
	}
	return paths, nil
}

// CopySaveBundleSafely 成组复制主存档和联机附加数据。
// 职责：先校验全部目标冲突，再复用已校验的文件复制；失败时只清理本次新建且 hash 匹配的文件。
// 使用：服务层导入、导出单个存档时调用，目标为用户选择的目录。
// 边界：不覆盖不同内容的已有文件；源数据始终保留，已有相同内容文件不参与回滚。
func CopySaveBundleSafely(sourcePath string, targetRoot string) error {
	_, err := CopySaveBundlesSafely([]string{sourcePath}, targetRoot)
	return err
}

// CopySaveBundlesSafely 职责：成组复制并返回去重后的主存档数量。
// 使用：无需刷新索引的复制或导出；边界：附档不计入主存档数量，冲突时不覆盖已有内容。
func CopySaveBundlesSafely(sourcePaths []string, targetRoot string) (int, error) {
	counts, err := CopySaveBundlesWithFinalize(sourcePaths, targetRoot, nil)
	return counts.Added + counts.Reused, err
}

// SaveImportCounts 职责：区分本批新增和复用的主存档及附档；使用：导入成功提示；边界：按目标去重。
type SaveImportCounts struct {
	// Added 职责：统计新增主存档；使用：导入成功提示；边界：不计附档和复用项。
	Added int
	// Reused 职责：统计同名同内容的已有主存档；使用：导入成功提示；边界：每个目标只计一次。
	Reused int
	// AddedCompanions 职责：统计随新主存档复制的附档；使用：导入成功提示；边界：不计已有副本。
	AddedCompanions int
	// CompletedCompanions 职责：统计为已有主档补齐的附档；使用：导入成功提示；边界：不计随新存档复制的附档。
	CompletedCompanions int
}

// CopySaveBundlesWithFinalize 职责：提交主存档和同名附档，在回滚范围内执行索引刷新。
// 使用：存档导入传入刷新回调，导出传 nil；边界：回调只读已提交文件，索引须在回调内整批写入。
// 逻辑流：展开并去重文件组 => 预检及发布 => 刷新索引，失败撤回本批新增 => 按目标统计结果。
func CopySaveBundlesWithFinalize(sourcePaths []string, targetRoot string, finalize func() error) (SaveImportCounts, error) {
	targetRoot = cleanResourcePath(targetRoot)
	if targetRoot == "" {
		return SaveImportCounts{}, fmt.Errorf("目标目录为空")
	}
	paths := make([]string, 0, len(sourcePaths)*2)
	seen := make(map[string]bool)
	for _, source := range sourcePaths {
		source = cleanResourcePath(source)
		if strings.EqualFold(filepath.Ext(source), ".server") {
			continue
		}
		absolute, err := filepath.Abs(source)
		if err != nil {
			return SaveImportCounts{}, err
		}
		if seen[strings.ToLower(absolute)] {
			continue
		}
		bundle, err := SaveBundlePaths(source)
		if err != nil {
			return SaveImportCounts{}, err
		}
		for _, member := range bundle {
			absolute, err := filepath.Abs(member)
			if err != nil {
				return SaveImportCounts{}, err
			}
			key := strings.ToLower(absolute)
			if !seen[key] {
				seen[key] = true
				paths = append(paths, member)
			}
		}
	}
	if len(paths) == 0 {
		return SaveImportCounts{}, fmt.Errorf("请选择 .dsv 主存档文件")
	}
	for _, source := range sourcePaths {
		absolute, err := filepath.Abs(cleanResourcePath(source))
		if err != nil {
			return SaveImportCounts{}, err
		}
		if !seen[strings.ToLower(absolute)] {
			return SaveImportCounts{}, fmt.Errorf("附加数据未配对，请同时选择同名 .dsv 存档: %s", source)
		}
	}
	refreshFailed := false
	files, err := commitResourceBatch(paths, []string{targetRoot}, func(_ []ImportedFilePlan) error {
		if finalize != nil {
			if err := finalize(); err != nil {
				refreshFailed = true
				return fmt.Errorf("刷新存档索引失败: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		var rollbackErr *resourceBatchRollbackError
		if finalize != nil && errors.As(err, &rollbackErr) {
			return SaveImportCounts{}, fmt.Errorf("部分已复制的文件未能安全撤回，请重新扫描存档: %w", err)
		}
		if refreshFailed {
			return SaveImportCounts{}, fmt.Errorf("未保留本次新增文件: %w", err)
		}
		return SaveImportCounts{}, err
	}
	return summarizeSaveImport(files), nil
}

// summarizeSaveImport 职责：按去重后的目标统计主存档及附档；使用：提交成功后；边界：附档只能与已验证的主存档配对。
func summarizeSaveImport(files []ImportedFilePlan) SaveImportCounts {
	counts := SaveImportCounts{}
	added := make(map[string]bool)
	for _, file := range files {
		extension := filepath.Ext(file.RelativePath)
		if !strings.EqualFold(extension, ".dsv") {
			continue
		}
		if file.Created {
			counts.Added++
			added[strings.ToLower(strings.TrimSuffix(file.RelativePath, extension))] = true
		} else {
			counts.Reused++
		}
	}
	for _, file := range files {
		extension := filepath.Ext(file.RelativePath)
		if !file.Created || !strings.EqualFold(extension, ".server") {
			continue
		}
		if added[strings.ToLower(strings.TrimSuffix(file.RelativePath, extension))] {
			counts.AddedCompanions++
		} else {
			counts.CompletedCompanions++
		}
	}
	return counts
}

// copyResourceBatch 职责：批量导入存档、机甲或球壳；使用：各类型先检查文件与根目录授权；边界：复用文件不参与回滚。
func copyResourceBatch(paths []string, roots ...string) error {
	_, err := commitResourceBatch(paths, roots, nil)
	return err
}

// resourceBatchFile 职责：关联预检结果、同卷临时文件和本次发布证据；使用：批量提交及失败清理；边界：复用目标没有临时文件或删除权限。
type resourceBatchFile struct {
	plan      ImportedFilePlan
	temp      string
	identity  os.FileInfo
	published bool
}

// planResourceBatch 职责：逐个核对所有来源、目标和批内重名；使用：任何文件暂存之前；边界：按真实路径读取，不展开文件名中的环境变量。
func planResourceBatch(paths, roots []string) ([]resourceBatchFile, error) {
	for _, root := range roots {
		if root == "" {
			return nil, fmt.Errorf("目标目录为空")
		}
		if err := checkLibraryRoot(root); err != nil {
			return nil, err
		}
	}
	files := make([]resourceBatchFile, 0, len(paths)*len(roots))
	targetHashes := make(map[string]string)
	for _, source := range paths {
		source = cleanResourcePath(source)
		info, err := os.Lstat(source)
		if err != nil {
			return nil, fmt.Errorf("读取源文件失败: %w", err)
		}
		if !info.Mode().IsRegular() || !filepath.IsLocal(filepath.Base(source)) {
			return nil, fmt.Errorf("来源不是普通文件: %s", source)
		}
		hash, size, err := HashFile(source)
		if err != nil {
			return nil, err
		}
		for _, root := range roots {
			name := filepath.Base(source)
			target := filepath.Join(root, name)
			key := strings.ToLower(target)
			if previous, exists := targetHashes[key]; exists {
				if previous != hash {
					return nil, fmt.Errorf("选择的资源包含同名不同内容文件: %s", target)
				}
				continue
			}
			targetHashes[key] = hash
			plan := ImportedFilePlan{SourcePath: source, TargetPath: target, RelativePath: name, SHA256: hash, FileSize: size}
			if info, err := os.Lstat(target); err == nil {
				if !info.Mode().IsRegular() {
					return nil, fmt.Errorf("目标不是普通文件: %s", target)
				}
				targetHash, _, err := HashFile(target)
				if err != nil {
					return nil, err
				}
				if hash != targetHash {
					return nil, fmt.Errorf("目标文件已存在且内容不同: %s", target)
				}
			} else if !os.IsNotExist(err) {
				return nil, err
			} else {
				if _, err := os.Lstat(target + ".dsbox.tmp"); !os.IsNotExist(err) {
					return nil, fmt.Errorf("目标临时文件被占用，请稍后重试: %s", target)
				}
				plan.Created = true
			}
			files = append(files, resourceBatchFile{plan: plan})
		}
	}
	return files, nil
}

// prepare 职责：把新增文件暂存到目标同卷并复核哈希；使用：整批预检通过后；边界：已存在的相同文件不改动。
func (file *resourceBatchFile) prepare() error {
	if !file.plan.Created {
		return nil
	}
	root := filepath.Dir(file.plan.TargetPath)
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(root, ".dsbox-batch-*.dsbox.tmp")
	if err != nil {
		return err
	}
	file.temp = temp.Name()
	file.identity, err = temp.Stat()
	if err != nil {
		return errors.Join(err, temp.Close())
	}
	if err := copyIntoTemporaryFile(file.plan.SourcePath, temp); err != nil {
		return err
	}
	hash, size, err := HashFile(file.temp)
	if err != nil {
		return err
	}
	if hash != file.plan.SHA256 || size != file.plan.FileSize {
		return fmt.Errorf("导入期间源文件发生变化，请重新选择: %s", file.plan.SourcePath)
	}
	return nil
}

// cleanup 职责：清理本次暂存位置；使用：发布和回滚后；边界：已移走或被外部替换的名称不处理。
func (file *resourceBatchFile) cleanup() {
	if file.temp != "" {
		if info, err := os.Lstat(file.temp); err == nil && (file.identity == nil || os.SameFile(info, file.identity)) {
			_ = os.Remove(file.temp)
		}
	}
}

// checkPublished 职责：核对指定位置的发布对象身份和内容；使用：回滚移入暂存前后；边界：不认领字节相同的替代对象。
func (file *resourceBatchFile) checkPublished(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, file.identity) {
		return fmt.Errorf("目标文件已被替换，未回滚: %s", file.plan.TargetPath)
	}
	hash, size, err := HashFile(path)
	if err != nil {
		return err
	}
	if hash != file.plan.SHA256 || size != file.plan.FileSize {
		return fmt.Errorf("目标文件已被修改，未回滚: %s", file.plan.TargetPath)
	}
	return nil
}

// rollback 职责：撤回本次发布且未被接管的文件；使用：发布或索引回调失败后；边界：已有文件不参与回滚。
// 逻辑流：1. 预检目标 => 2. 无覆盖移入同卷私有暂存 => 3. 复验后删除或还原 => 4. 清理空暂存目录。
func (file *resourceBatchFile) rollback() (err error) {
	if !file.published {
		return nil
	}
	target := file.plan.TargetPath
	if err := file.checkPublished(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	// 资源扫描会跳过此目录，内部文件名也不会被启动恢复当作可删除的临时文件。
	stage, err := os.MkdirTemp(filepath.Dir(target), ".dsbox.rollback-")
	if err != nil {
		return fmt.Errorf("建立同卷回滚暂存目录失败: %w", err)
	}
	retained := false
	defer func() {
		if !retained {
			if cleanupErr := os.Remove(stage); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("清理回滚暂存目录失败: %w", cleanupErr))
			}
		}
	}()
	staged := filepath.Join(stage, "payload")
	if err := fileops.MoveNew(target, staged); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("移入回滚暂存失败: %w", err)
	}
	retained, err = file.finishRollback(staged)
	return err
}

// finishRollback 职责：在私有暂存内复核后删除，或将文件放回原位；使用：无覆盖移动成功后。
// 边界：原位被占用时保留暂存文件并返回位置，暂存区的清理由调用方处理。
func (file *resourceBatchFile) finishRollback(staged string) (retained bool, err error) {
	cause := file.checkPublished(staged)
	if cause == nil {
		removeErr := os.Remove(staged)
		if removeErr == nil || errors.Is(removeErr, os.ErrNotExist) {
			return false, nil
		}
		cause = fmt.Errorf("撤回新增文件失败: %w", removeErr)
	}
	target := file.plan.TargetPath
	if restoreErr := fileops.MoveNew(staged, target); restoreErr != nil {
		failure := errors.Join(cause, restoreErr)
		if _, statErr := os.Lstat(staged); errors.Is(statErr, os.ErrNotExist) {
			return false, fmt.Errorf("回滚暂存文件已不存在，无法原位还原 %s: %w", target, failure)
		}
		return true, fmt.Errorf("无法原位还原 %s，回滚文件保留在 %s: %w", target, staged, failure)
	}
	return false, fmt.Errorf("未能安全撤回，文件已原位还原 %s: %w", target, cause)
}

// resourceBatchRollbackError 职责：标识无法撤回的已发布资源；使用：存档导入提示重扫；边界：保留原始文件错误。
type resourceBatchRollbackError struct{ error }

// Unwrap 职责：保留底层文件错误链；使用：调用方检查回滚原因；边界：不替换发布或索引错误。
func (err *resourceBatchRollbackError) Unwrap() error { return err.error }

// commitResourceBatch 职责：在全部目标校验成功后分批发布；使用：蓝图刷新列表、存档及多根资源导入。
// 边界：只发布到空缺位置，回调不应更改文件，任何失败均按本次实际发布证据逆序回滚。
// 逻辑流：整批预检 => 同卷暂存并验哈希 => 排他发布并复核复用项 => 执行回调，失败撤回新增。
func commitResourceBatch(paths, roots []string, finalize func([]ImportedFilePlan) error) (result []ImportedFilePlan, err error) {
	files, err := planResourceBatch(paths, roots)
	if err != nil {
		return nil, err
	}
	done := false
	defer func() {
		for i := len(files) - 1; i >= 0; i-- {
			if !done {
				if rollbackErr := files[i].rollback(); rollbackErr != nil {
					err = errors.Join(err, &resourceBatchRollbackError{rollbackErr})
				}
			}
			files[i].cleanup()
		}
	}()
	for i := range files {
		if err := files[i].prepare(); err != nil {
			return nil, err
		}
	}
	result = make([]ImportedFilePlan, 0, len(files))
	for i := range files {
		file := &files[i]
		target := file.plan.TargetPath
		if file.plan.Created {
			if err := fileops.PublishNew(file.temp, target); err != nil {
				return nil, fmt.Errorf("提交资源失败，目标已存在或不可写: %s: %w", target, err)
			}
			file.published = true
		} else {
			info, err := os.Lstat(target)
			if err != nil || !info.Mode().IsRegular() {
				return nil, fmt.Errorf("复用目标已变化: %s", target)
			}
			hash, _, err := HashFile(target)
			if err != nil || hash != file.plan.SHA256 {
				return nil, fmt.Errorf("复用目标内容已变化: %s", target)
			}
		}
		result = append(result, file.plan)
	}
	if finalize != nil {
		if err := finalize(result); err != nil {
			return nil, err
		}
	}
	done = true
	return result, nil
}

// MoveSaveBundleSafely 成组移动或重命名存档及联机数据。
// 职责：预检全部目标后移动文件；跨卷时使用快照复制，后续失败则按原路径恢复已完成文件。
// 使用：服务层传入同目录新存档路径，或快照目录下保留相对结构的存档路径。
// 边界：不覆盖目标；附加文件缺失不阻塞单机存档，回滚错误与原错误一并返回。
func MoveSaveBundleSafely(sourcePath string, targetPath string) error {
	if !strings.EqualFold(filepath.Ext(targetPath), ".dsv") {
		return fmt.Errorf("目标存档必须使用 .dsv 扩展名")
	}
	paths, err := SaveBundlePaths(sourcePath)
	if err != nil {
		return err
	}
	targets := []string{targetPath}
	for _, source := range paths[1:] {
		targets = append(targets, strings.TrimSuffix(targetPath, filepath.Ext(targetPath))+filepath.Ext(source))
	}
	for _, target := range targets {
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("目标文件已存在: %s", target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for index, source := range paths {
		_, err := MoveFileToSnapshotSafely(source, filepath.Dir(targets[index]), filepath.Base(targets[index]))
		if err == nil {
			continue
		}
		// 跨卷移动可能在复制成功、删除源失败后留下副本，源仍在时只清理内容一致的目标。
		for rollbackIndex := index; rollbackIndex >= 0; rollbackIndex-- {
			original := paths[rollbackIndex]
			moved := targets[rollbackIndex]
			if _, statErr := os.Stat(moved); statErr != nil {
				continue
			}
			if _, statErr := os.Stat(original); statErr == nil {
				hash, _, hashErr := HashFile(original)
				if hashErr != nil {
					err = errors.Join(err, hashErr)
				} else {
					err = errors.Join(err, RemoveFileIfHashMatches(moved, hash))
				}
			} else {
				_, restoreErr := MoveFileToSnapshotSafely(moved, filepath.Dir(original), filepath.Base(original))
				err = errors.Join(err, restoreErr)
			}
		}
		return err
	}
	return nil
}
