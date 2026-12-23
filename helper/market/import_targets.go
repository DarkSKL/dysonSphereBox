package market

// 文件职责：按环境服务的真实入库规则确定名称和目标，保护所有未登记及非本资源的目标。
// 使用：市场下载通过校验后，在环境操作前选定目标。
// 边界：仅重命名本次下载临时区内的来源，不移动、覆盖或清理用户的文件。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	api "DysonSphereBox/apiDefinition/market"
	env "DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/forum"
	"DysonSphereBox/helper/modDependence/fileops"
)

// ImportOwnership 职责：描述旧导入目标的实时归属核验；使用：更新前安全决策；边界：只读磁盘，不删除或修改用户文件。
type ImportOwnership struct {
	// Existing、Missing、Mismatch 职责：区分实际存在、缺失及指纹不符的副本。使用：核验完整性。边界：不代表已取得替换权。
	Existing []string
	Missing  []string
	Mismatch []string
}

// VerifyImportOwnership 职责：逐一核验旧导入目标指纹；使用：精准更新前防误删；边界：缺少历史指纹按保守策略视为不匹配。
func VerifyImportOwnership(record LocalImportRecord) (ImportOwnership, error) {
	var result ImportOwnership
	for _, target := range record.TargetPaths {
		info, err := os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			result.Missing = append(result.Missing, target)
			continue
		}
		if err != nil {
			return result, err
		}
		if record.ResourceType == "save" && info.Mode().IsRegular() {
			companion := strings.TrimSuffix(target, filepath.Ext(target)) + ".server"
			if _, companionErr := os.Lstat(companion); companionErr == nil {
				result.Mismatch = append(result.Mismatch, target)
				continue
			} else if !errors.Is(companionErr, fs.ErrNotExist) {
				return result, companionErr
			}
		}
		result.Existing = append(result.Existing, target)
		owned := false
		if record.directory() {
			if info.Mode()&os.ModeSymlink != 0 {
				result.Mismatch = append(result.Mismatch, target)
				continue
			}
			if record.TreeSHA256 != "" && info.IsDir() {
				actual, hashErr := HashImportTree(target)
				if hashErr != nil {
					result.Mismatch = append(result.Mismatch, target)
					continue
				}
				owned = strings.EqualFold(actual, record.TreeSHA256)
			}
		} else if record.SHA256 != "" && info.Mode().IsRegular() {
			actual, _, hashErr := env.HashFile(target)
			if hashErr != nil {
				return result, hashErr
			}
			owned = strings.EqualFold(actual, record.SHA256)
		}
		if !owned {
			result.Mismatch = append(result.Mismatch, target)
		}
	}
	return result, nil
}

// directory 职责：识别存储形态。使用：按目录树或普通文件核验。边界：单蓝图与蓝图合集不能互换指纹。
func (r LocalImportRecord) directory() bool {
	return r.ResourceType == "mod" || (r.ResourceType == "blueprint" && strings.EqualFold(filepath.Ext(r.FileName), ".zip"))
}

// CheckIntegrity 职责：核对每个目标的当前指纹。使用：提交前和重复导入时验证。边界：任何副本缺失或存在联机附档都拒绝。
func (r LocalImportRecord) CheckIntegrity() error {
	status, err := VerifyImportOwnership(r)
	if err != nil {
		return err
	}
	if len(r.TargetPaths) == 0 || len(status.Existing) != len(r.TargetPaths) || len(status.Mismatch) != 0 {
		return fmt.Errorf("本机资源不完整、已改动或包含联机附加数据")
	}
	return nil
}

// ImportPlan 职责：保存一次导入的来源和全部落盘证据。使用：市场服务按本计划执行。边界：Previous 仅表示允许暂存的本资源旧副本。
type ImportPlan struct {
	// LocalImportRecord 职责：记录入库前预期内容和位置。使用：提交时逐项确认。边界：不含未通过校验的路径。
	LocalImportRecord
	// Author 职责：保存市场发布者名称。使用：提交或复用时登记展示信息。边界：不参与目标选名或所有权判断。
	Author string
	// Summary 职责：保存市场卡片简介。使用：补齐合集说明。边界：保留表情短码，不参与文件指纹计算。
	Summary string
	// SourcePath 职责：保存临时文件或目录。使用：环境服务入库。边界：内联内容为空。
	SourcePath string
	// Code 职责：保存已校验的文本。使用：内联入库或球壳回执。边界：不存入索引。
	Code string
	// Count 职责：记录实际资源数。使用：返回导入结果。边界：仅合集可能大于一。
	Count int
	// Previous 职责：保存可以移走的旧目标。使用：启用状态及回滚。边界：共享、跨根和未授权旧目标一律为空。
	Previous *LocalImportRecord
	// owner 职责：保留创建身份供原位操作前复核。使用：避免手工重建同内容文件后被接管。边界：仅用于当前索引事务。
	owner *storedImport
	// RepairPath 职责：标记同版本机甲缺失的唯一镜像。使用：补齐时只跟踪新增位置。边界：不得移走剩余原件。
	RepairPath string
	// Reused、Renamed、Preserved 职责：区分复用、避让和保留旧版。使用：控制写入及消息。边界：复用不更新所有权。
	Reused, Renamed, Preserved bool
}

// AlignSourceName 职责：把临时来源的基名对齐到选定的入库名称，兼容旧版市场目录。
// 使用：PrepareImport 选名后或原地更新沿用旧名称时调用；临时区统一由下载任务回收。
// 边界：仅在本次下载目录内排他移动，短暂占用由共享文件操作处理，失败保留原路径。
// 逻辑流：1. 核对来源和单段名称 => 2. 同名直接复用 => 3. 移入独立目录，成功后更新计划。
func (plan *ImportPlan) AlignSourceName(tempDir, name string) error {
	rel, err := filepath.Rel(tempDir, plan.SourcePath)
	if err != nil || !filepath.IsAbs(tempDir) || !filepath.IsLocal(rel) || rel == "." ||
		!filepath.IsLocal(name) || name == "." || filepath.Base(name) != name {
		return fmt.Errorf("导入来源或目标名称无效")
	}
	if filepath.Base(plan.SourcePath) == name {
		return nil
	}
	stage, err := os.MkdirTemp(tempDir, "import-")
	if err != nil {
		return err
	}
	target := filepath.Join(stage, name)
	if err := fileops.MoveNew(plan.SourcePath, target); err != nil {
		return err
	}
	plan.SourcePath = target
	return nil
}

// importRoots 职责：按环境服务的分工定位目标根；使用：单文件和模组导入；边界：不创建或授权推断出的游戏目录。
// 逻辑流：1. 存档单独定位游戏目录 => 2. 其它类型查找便携库根 => 3. 机甲按需补充游戏侧副本位置。
func importRoots(kind string) ([]string, error) {
	resolver := env.Resolver{}
	if kind == "save" {
		root := resolver.ResolveSaveRoot()
		if root.NeedConfirm || !root.Exists || !filepath.IsAbs(root.Path) {
			return nil, fmt.Errorf("未找到存档目录")
		}
		return []string{root.Path}, nil
	}
	name, ok := resolver.LibrarySubdir(kind)
	if !ok {
		return nil, fmt.Errorf("不支持的资源库类型: %s", kind)
	}
	root, err := resolver.LibraryRoot(name)
	if err != nil {
		return nil, err
	}
	roots := []string{root}
	if kind == "mecha" {
		destination := resolver.ResolveMechaRoot()
		game := destination.Path
		if destination.NeedConfirm || !filepath.IsAbs(game) {
			return nil, fmt.Errorf("请先选择机甲皮肤目录")
		}
		if !strings.EqualFold(game, root) {
			roots = append(roots, game)
		}
	}
	return roots, nil
}

// currentTargetName 职责：验证记录是否仍完整位于当前根目录集合。使用：重导复用、替换和提交前检查。
// 边界：仅允许一级目标，不能按旧根的基名跨目录迁移，镜像必须同名且不重复。
func currentTargetName(record LocalImportRecord, roots []string) string {
	if len(roots) == 0 || len(record.TargetPaths) != len(roots) {
		return ""
	}
	name := filepath.Base(record.TargetPaths[0])
	if !validTargetName(name) || (!record.directory() && (!ValidExtension(record.ResourceType, filepath.Ext(name)) || strings.EqualFold(filepath.Ext(name), ".zip"))) {
		return ""
	}
	for _, root := range roots {
		expected := filepath.Join(root, name)
		found := false
		for _, path := range record.TargetPaths {
			if strings.EqualFold(filepath.Clean(path), expected) {
				found = true
				break
			}
		}
		if !found {
			return ""
		}
	}
	return name
}

// validTargetName 职责：限制一级落盘名。使用：旧目标复用和新选名。边界：拒绝临时资源、路径片段和会被环境服务再次展开的名称。
func validTargetName(name string) bool {
	return filepath.IsLocal(name) && filepath.Base(name) == name && strings.Trim(name, ". ") == name &&
		!strings.ContainsAny(name, "$<>:\"/\\|?*\x00") && !strings.HasPrefix(strings.ToLower(name), ".dsbox")
}

// checkedRoots 职责：检查当前已确认的资源根。使用：选名前与落盘时复核。边界：不修改配置，不跟随根目录链接。
func checkedRoots(kind string) ([]string, error) {
	roots, err := importRoots(kind)
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			return nil, fmt.Errorf("资源目录无效")
		}
		info, err := os.Lstat(root)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
			return nil, fmt.Errorf("资源根目录不是普通目录：%s", root)
		}
	}
	return roots, nil
}

// unoccupied 职责：检查一个路径是否确实空闲。使用：选名和暂存后的最终检查。边界：任何已存在的目标都视为占用，读取失败不能推断为空。
func unoccupied(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	return false, err
}

// availableImportTarget 职责：检查目标和关联文件。使用：只有可替换的旧目标允许已存在。边界：存档副档和临时写入始终避让。
func availableImportTarget(kind, target string, replacing bool) (bool, error) {
	if kind == "save" {
		companion := strings.TrimSuffix(target, filepath.Ext(target)) + ".server"
		if free, err := unoccupied(companion); !free || err != nil {
			return false, err
		}
	}
	if free, err := unoccupied(target + ".dsbox.tmp"); !free || err != nil {
		return false, err
	}
	if replacing {
		return true, nil
	}
	return unoccupied(target)
}

// CheckTargets 职责：复核当前目录与计划一致。使用：停用前、写入前及登记前。边界：不能把预检过的名称改回另一个候选。
func (plan ImportPlan) CheckTargets() error {
	roots, err := checkedRoots(plan.ResourceType)
	if err != nil {
		return err
	}
	if currentTargetName(plan.LocalImportRecord, roots) == "" {
		return fmt.Errorf("资源目录已切换，请重新导入")
	}
	for _, target := range plan.TargetPaths {
		ok, err := availableImportTarget(plan.ResourceType, target, true)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("导入位置已出现临时文件或联机附加数据，请重新导入")
		}
	}
	return nil
}

// PrepareImport 职责：仅为新资源预检来源并选定空位。使用：没有旧记录的独立预检。边界：市场实际提交需使用持锁索引的 PrepareImport。
func PrepareImport(r api.ResourceSummaryDTO, code string, file *forum.VerifiedDownload) (ImportPlan, error) {
	return (&ImportIndex{}).PrepareImport(r, code, file)
}

// PrepareImport 职责：按版本、当前目录和独占指纹确定复用、更新或另存。使用：服务拿到已核验下载后调用。
// 边界：不因内容相同认领未登记的本机资源，不移走旧根文件或他人持有的目标。
// 逻辑流：拒绝过期响应 => 校验来源和当前根 => 完整同版复用 => 仅允许独占且由市场创建的旧目标原位更新 => 统一选名。
func (idx *ImportIndex) PrepareImport(r api.ResourceSummaryDTO, code string, file *forum.VerifiedDownload) (ImportPlan, error) {
	old := idx.previous
	if old != nil && (old.ResourceType != r.ResourceType || old.VersionNumber > r.VersionNumber) {
		return ImportPlan{}, Failure("stale", "本机版本较新或资源类型已变化，请刷新后重试")
	}
	plan, name, err := prepareSource(r, code, file)
	if err != nil {
		return plan, err
	}
	roots, err := checkedRoots(r.ResourceType)
	if err != nil {
		return plan, err
	}
	if old != nil {
		plan.Preserved = true
		oldName := currentTargetName(old.LocalImportRecord, roots)
		for _, path := range old.TargetPaths {
			if idx.reservedTarget(path) {
				oldName = ""
				break
			}
		}
		if oldName != "" {
			status, err := VerifyImportOwnership(old.LocalImportRecord)
			if err != nil {
				return plan, err
			}
			if len(status.Mismatch) == 0 && (len(old.TargetIDs) == 0 || old.sameObjects(status.Existing)) {
				same := old.MatchesVersion(r.VersionNumber, plan.SHA256) && old.directory() == plan.directory() && strings.EqualFold(old.TreeSHA256, plan.TreeSHA256)
				if len(status.Missing) == 0 && same && (r.ResourceType != "mod" || old.matchesModCopy(old.TargetPaths)) {
					plan.Reused, plan.Preserved = true, false
					plan.TargetPaths = old.TargetPaths
					return plan, plan.CheckTargets()
				}
				// 仅允许同一对根、已有创建凭据且剩余副本未改动的机甲补齐或原位升级。
				partial := plan.ResourceType == "mecha" && len(status.Missing) == 1 && len(status.Existing) == 1
				if len(old.TargetIDs) != 0 && (len(status.Missing) == 0 || partial) {
					previous := old.LocalImportRecord
					previous.TargetPaths = status.Existing
					plan.Previous, plan.owner, plan.Preserved = &previous, old, false
					if partial && same {
						plan.RepairPath = status.Missing[0]
					}
					if old.directory() == plan.directory() {
						name = oldName
					}
				}
			}
		}
	}
	if err := idx.selectTargets(&plan, name, roots); err != nil {
		return plan, err
	}
	if file != nil && !(plan.ResourceType == "blueprint" && plan.directory()) {
		if err := plan.AlignSourceName(file.TempDir, filepath.Base(plan.TargetPaths[0])); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// selectTargets 职责：为所有镜像选定同一名称。使用：避让已存在、正在写入或其它资源占用的路径。
// 边界：更新仅允许沿用已核验的同形态旧目标，内联蓝图使用计划中的目标名。
func (idx *ImportIndex) selectTargets(plan *ImportPlan, name string, roots []string) error {
	ext := ""
	if !plan.directory() {
		ext = filepath.Ext(name)
	}
	base := strings.ReplaceAll(strings.Trim(strings.TrimSuffix(name, ext), ". "), "$", "_")
	if base == "" || !validTargetName(base+ext) {
		base = fmt.Sprintf("%s-%d", plan.ResourceType, plan.ResourceID)
	}
	replacing := plan.Previous != nil && plan.Previous.directory() == plan.directory()
	for n := 0; n < 100; n++ {
		name = base + ext
		if n > 0 {
			stem := []rune(base)
			if len(stem) > 90 {
				stem = stem[:90]
			}
			name = fmt.Sprintf("%s-市场-%d-%d-%d%s", string(stem), plan.ResourceID, plan.VersionNumber, n, ext)
		}
		targets := make([]string, 0, len(roots))
		for _, root := range roots {
			target := filepath.Join(root, name)
			if idx.reservedTarget(target) {
				break
			}
			owned := replacing && strings.EqualFold(name, filepath.Base(plan.Previous.TargetPaths[0]))
			ok, err := availableImportTarget(plan.ResourceType, target, owned)
			if err != nil {
				return err
			}
			if !ok {
				break
			}
			targets = append(targets, target)
		}
		if len(targets) == len(roots) {
			plan.TargetPaths = targets
			plan.Renamed = n > 0
			return nil
		}
		if replacing {
			return fmt.Errorf("原位置正在写入或出现联机附加数据，请稍后重试")
		}
	}
	return fmt.Errorf("本机已有过多同名资源，请整理后重试")
}
