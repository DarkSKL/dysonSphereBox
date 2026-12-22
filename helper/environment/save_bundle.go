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

// CopySaveBundlesSafely 批量复制主存档与同名联机数据并返回主存档数量。
// 职责：展开并去重文件组，预检整批目标，失败时按写入证据清理本次新增文件。
// 使用：存档导入调用；同时选择已配对的 .server 时不重复导入或增加存档计数。
// 边界：独立附加文件和其它扩展名返回错误；不覆盖不同内容文件，不清理原有文件。
// 逻辑流：1. 校验并展开主存档 => 2. 检查选择和目标冲突 => 3. 逐个复制 => 4. 失败则逆序回滚。
func CopySaveBundlesSafely(sourcePaths []string, targetRoot string) (int, error) {
	targetRoot = cleanResourcePath(targetRoot)
	if targetRoot == "" {
		return 0, fmt.Errorf("目标目录为空")
	}
	paths := make([]string, 0, len(sourcePaths)*2)
	seen := make(map[string]bool)
	count := 0
	for _, source := range sourcePaths {
		source = cleanResourcePath(source)
		if strings.EqualFold(filepath.Ext(source), ".server") {
			continue
		}
		absolute, err := filepath.Abs(source)
		if err != nil {
			return 0, err
		}
		if seen[strings.ToLower(absolute)] {
			continue
		}
		bundle, err := SaveBundlePaths(source)
		if err != nil {
			return 0, err
		}
		count++
		for _, member := range bundle {
			absolute, err := filepath.Abs(member)
			if err != nil {
				return 0, err
			}
			key := strings.ToLower(absolute)
			if !seen[key] {
				seen[key] = true
				paths = append(paths, member)
			}
		}
	}
	if count == 0 {
		return 0, fmt.Errorf("请选择 .dsv 主存档文件")
	}
	for _, source := range sourcePaths {
		absolute, err := filepath.Abs(cleanResourcePath(source))
		if err != nil {
			return 0, err
		}
		if !seen[strings.ToLower(absolute)] {
			return 0, fmt.Errorf("附加数据未配对，请同时选择同名 .dsv 存档: %s", source)
		}
	}
	if err := copyResourceBatch(paths, targetRoot); err != nil {
		return 0, err
	}
	return count, nil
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

// checkPublished 职责：核对本次写入的文件身份及实际内容；使用：失败回滚前；边界：外部替换成相同字节也不接管。
func (file *resourceBatchFile) checkPublished() error {
	info, err := os.Lstat(file.plan.TargetPath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, file.identity) {
		return fmt.Errorf("目标文件已被替换，未回滚: %s", file.plan.TargetPath)
	}
	hash, _, err := HashFile(file.plan.TargetPath)
	if err != nil || hash != file.plan.SHA256 {
		return fmt.Errorf("目标文件已被修改，未回滚: %s", file.plan.TargetPath)
	}
	return nil
}

// rollback 职责：只回收本次提交且未被改动的文件；使用：发布或回调失败后逆序执行；边界：已有文件不参与回滚。
func (file *resourceBatchFile) rollback() error {
	if !file.published {
		return nil
	}
	if err := file.checkPublished(); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return os.Remove(file.plan.TargetPath)
}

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
				err = errors.Join(err, files[i].rollback())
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
