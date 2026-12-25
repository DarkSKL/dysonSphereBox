package legacy

// 文件职责：读取旧安装会话日志中的恢复证据。
// 使用：启动迁移和写入门禁；边界：兼容已有 JSON 及列，只解析本阶段使用的字段。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/datatypes"
)

// manifest 职责：保存恢复需要的旧会话字段；使用：校验后建立回滚计划；边界：旧计划目录没有可用的写入证据。
type manifest struct {
	Conflict                  *contract.InstallConflictDTO
	ConfirmedFiles            []contract.InstallConflictDTO
	Decisions                 []contract.InstallConflictDecisionDTO
	PlannedComponents         []struct{ ComponentKey string }
	ForceRootReinstall        bool
	StartedAt                 time.Time
	InstalledComponents       []string
	ReusedComponents          []string
	InstalledFiles            []fileEvidence
	UntrackedFiles            []fileEvidence
	RemovedVersionFiles       []fileEvidence
	VersionReplacements       []replacement
	PreviousPackage           *installed.ModInstalledPackage
	PreviousComponents        []installed.ModInstalledComponent
	PreviousPackageComponents []string
	CleanedAt                 string
	LegacyFilesRestoredAt     string
	// LegacyProgressArchivedAt 职责：记录不可继续的原始进度已归档；使用：阶段恢复后的重试；边界：只与归档在同一事务写入。
	LegacyProgressArchivedAt string
	// invalidContinuation 职责：标记只能回滚的旧清单；使用：已独立解析回滚字段后；边界：忽略损坏选择，仍核对所有恢复证据。
	invalidContinuation bool
}

// fileEvidence 职责：读取旧记录的文件元数据和回滚证据；使用：按目标建立逆向恢复；边界：未发布或身份不匹配的对象不提供删除授权。
type fileEvidence struct {
	installed.ModInstalledFile
	TargetExisted   bool
	BackupPath      string
	BeforeSHA256    string
	PendingWrite    bool
	WrittenID       string
	PreviousRecords []installed.ModInstalledFile
}

// replacement 职责：读取旧版本替换映射；使用：限制旧文件还原和继续目标；边界：旧引用在原安装成功事务前仍保持原样。
type replacement struct {
	OldComponentKey string
	NewComponentKey string
}

// readManifest 职责：兼容空清单并解码已知字段；使用：每包恢复前；边界：拒绝非对象和无效的已知字段。
func readManifest(raw datatypes.JSON) (manifest, error) {
	var result manifest
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return result, nil
	}
	fields, err := manifestFields(trimmed)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(trimmed, &result); err == nil {
		return result, nil
	}
	// 继续请求损坏时，只剔除决策字段再验证完整的回滚清单。
	for _, field := range []string{"conflict", "decisions", "confirmedfiles", "forcerootreinstall"} {
		delete(fields, field)
	}
	recovery, err := json.Marshal(fields)
	if err != nil {
		return manifest{}, err
	}
	result = manifest{invalidContinuation: true}
	if err := json.Unmarshal(recovery, &result); err != nil {
		return manifest{}, fmt.Errorf("旧会话清单的恢复字段类型或内容无效")
	}
	return result, nil
}

// manifestFields 职责：校验清单对象并保留字段原始值；使用：解析及单独辨别无写入的记录；边界：重复字段可能覆盖旧证据，不能按最后一次出现解释。
func manifestFields(raw []byte) (map[string]json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	fields := make(map[string]json.RawMessage)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return fields, nil
	}
	if raw[0] != '{' || !json.Valid(raw) {
		return nil, fmt.Errorf("旧会话清单必须是完整的 JSON 对象")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(name.(string))
		switch key {
		case "conflict", "decisions", "confirmedfiles", "forcerootreinstall", "startedat",
			"plannedcomponents", "resolveddependencies", "plannedtargetdirs", "installedcomponents", "reusedcomponents",
			"installedfiles", "untrackedfiles", "removedversionfiles", "versionreplacements", "previouspackage",
			"previouscomponents", "previouspackagecomponents", "cleanedat", "legacyfilesrestoredat", "legacyprogressarchivedat":
		default:
			return nil, fmt.Errorf("旧会话清单包含无法核对的字段")
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("旧会话清单存在重复字段")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[key] = value
	}
	return fields, nil
}

// marked 职责：判断文件与安装登记是否已经回滚；使用：旧清理与兼容阶段标记；边界：缺失或不合法的标记不得放行。
func marked(value string) bool {
	_, err := time.Parse(time.RFC3339Nano, value)
	return err == nil
}

// markManifest 职责：登记文件恢复阶段并保留旧诊断字段；使用：与安装登记恢复同事务提交；边界：不代表来源备份已恢复或任务已迁移。
func markManifest(raw datatypes.JSON, marker string, now time.Time) (datatypes.JSON, error) {
	object := map[string]json.RawMessage{}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &object); err != nil {
			return nil, err
		}
	}
	value, err := json.Marshal(now.Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	for key := range object {
		if strings.EqualFold(key, marker) {
			delete(object, key)
		}
	}
	object[marker] = value
	encoded, err := json.Marshal(object)
	return datatypes.JSON(encoded), err
}
