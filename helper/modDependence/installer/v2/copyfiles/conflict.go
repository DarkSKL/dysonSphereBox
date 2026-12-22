package copyfiles

// 文件职责：处理 V2 文件复制前的冲突检查和用户决策。
// 使用：批次预检在准备目标文件前调用，决定当前文件应复制、跳过、失败或返回待前端处理的冲突。
// 边界：只处理冲突和覆盖记录；不备份文件、不复制文件、不释放旧 installed 记录。

import (
	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/v2/copyconflict"
	"DysonSphereBox/helper/modDependence/installer/v2/installerror"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
	"DysonSphereBox/helper/modDependence/modownership"
	"fmt"
	"strings"
)

// prepareConflict 处理单文件冲突决策。
// 职责：检查目标文件冲突，并根据用户选项决定覆盖、跳过、失败或返回待处理冲突。
// 使用：Batch.Prepare 统一规划写入前调用。
// 边界：只处理冲突和覆盖记录；不备份文件、不释放旧记录。
func (session *copySession) prepareConflict(file installplan.File, target modownership.Target) (bool, error) {
	if target.Config {
		return target.Before == "", nil
	}
	for _, accepted := range session.confirmed {
		if accepted.ComponentKey != file.ComponentKey || !installpath.Equal(accepted.TargetPath, file.TargetPath) {
			continue
		}
		if !strings.EqualFold(accepted.IncomingSha256, file.Sha256) || !strings.EqualFold(accepted.ExistingSha256, target.Before) {
			accepted.IncomingSha256, accepted.ExistingSha256 = file.Sha256, target.Before
			accepted.Message = fmt.Sprintf("%s 在上次确认后发生变化，请重新确认", file.RelativePath)
			return false, &installerror.Conflict{Conflict: accepted}
		}
		if copyconflict.ResolveDecision(session.options, file) == contract.InstallConflictActionSkip {
			return false, nil
		}
	}
	if target.Before == "" || target.Owned && !target.Foreign {
		// 新目标、已完成来源预检的目标或同源正常升级。
		return true, nil
	}
	if strings.EqualFold(target.Before, file.Sha256) {
		// 保留内容相同的外部文件，但不会写入本包的可卸载清单。
		return false, nil
	}
	conflict, err := copyconflict.InspectFile(session.db, file, session.artifact)
	if err != nil {
		return false, err
	}
	if conflict == nil || !strings.EqualFold(conflict.ExistingSha256, target.Before) {
		return false, fmt.Errorf("目标归属或内容已变更，请重新安装：%s", file.RelativePath)
	}
	switch copyconflict.ResolveDecision(session.options, file) {
	case contract.InstallConflictActionSkip:
		return false, nil
	case contract.InstallConflictActionFail:
		return false, fmt.Errorf("用户选择终止安装：%s", conflict.Message)
	case contract.InstallConflictActionOverwrite:
		if target.Shared {
			return false, fmt.Errorf("该目标由其他模组共享，拒绝覆盖：%s", file.RelativePath)
		}
	default:
		return false, &installerror.Conflict{Conflict: *conflict}
	}
	session.overwrittenFiles = append(session.overwrittenFiles, file)
	return true, nil
}
