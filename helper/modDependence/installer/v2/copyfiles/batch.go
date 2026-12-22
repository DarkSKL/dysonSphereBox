package copyfiles

// 文件职责：预检一个 V2 包的全部组件，统一确认后按原顺序复制。
// 使用：安装器在持有 operationguard 时逐个添加已解析的计划。
// 边界：同一批次只读取一次初始归属，缺失组件重新规划后仍需完整预检，仅有实际变更时检查游戏占用。

import (
	"context"
	"fmt"

	"DysonSphereBox/helper/modDependence/installer/contract"
	"DysonSphereBox/helper/modDependence/installer/shared"
	"DysonSphereBox/helper/modDependence/installer/v2/artifact"
	"DysonSphereBox/helper/modDependence/installer/v2/cancel"
	"DysonSphereBox/helper/modDependence/installer/v2/installpath"
	"DysonSphereBox/helper/modDependence/installer/v2/installplan"
	"DysonSphereBox/helper/modDependence/modownership"
)

// Batch 职责：持有整个包的归属计划。使用：先 Prepare 各组件再统一 Confirm。边界：只能为同一主包确认一次。
type Batch struct {
	plan      *modownership.Plan
	key       string
	seen      map[string]bool
	confirmed bool
	// hasCopies 职责：标记实际复制任务。使用：确认批次前检查占用。边界：复用和跳过的目标不计入。
	hasCopies bool
}

// Prepared 职责：保存已核验的组件复制计划。使用：所有组件确认后调用 Copy。边界：只执行一次，不能替换目标或冲突决策。
type Prepared struct {
	batch   *Batch
	session *copySession
	files   []installplan.File
	copied  bool
}

// NewBatch 职责：在开始本轮规划时读取当前目录和两套归属。使用：整合包与单组件入口。边界：其它未恢复操作会阻止写入。
func NewBatch(key string) (*Batch, error) {
	db, err := shared.RequireDatabase()
	if err != nil {
		return nil, err
	}
	root, err := modownership.CurrentRoot()
	if err != nil {
		return nil, err
	}
	p, err := modownership.NewPlan(db, root)
	if err != nil {
		return nil, err
	}
	if err := p.GuardRemote(key); err != nil {
		return nil, err
	}
	return &Batch{plan: p, key: key, seen: map[string]bool{}}, nil
}

// Prepare 职责：预检来源、版本、冲突和配置策略。使用：逐个组件调用，纯缺失时改用新文件计划再次预检。
// 边界：复用只检查当前组件，不提前要求本批次的其他组件已写入磁盘。
func (b *Batch) Prepare(ctx context.Context, files []installplan.File, a artifact.Artifact, options contract.InstallRemotePackageOptions, start, end int) (*Prepared, error) {
	if b.confirmed || a.InstallRecordPackageKey() != b.key {
		return nil, fmt.Errorf("安装批次与组件不一致")
	}
	if a.ReuseExisting {
		return nil, b.plan.CheckComponentReuse(a.ComponentKey)
	}
	if err := b.plan.GuardRemote(a.ComponentKey); err != nil {
		return nil, err
	}
	if err := b.plan.CheckVersion(a.ComponentKey); err != nil {
		return nil, err
	}
	if err := b.plan.PlanRemote(b.key, a.ComponentKey, files); err != nil {
		return nil, err
	}
	s, err := newCopySession(ctx, files, a, options, start, end)
	if err != nil {
		return nil, err
	}
	s.root = b.plan.Root
	prepared := &Prepared{session: s, batch: b}
	for _, f := range files {
		if err := cancel.Check(ctx); err != nil {
			return nil, err
		}
		if f.PackageKey != b.key || f.ComponentKey != a.ComponentKey {
			return nil, fmt.Errorf("安装文件与组件归属不一致")
		}
		key := installpath.NormalizeForCompare(f.TargetPath)
		if b.seen[key] {
			if !f.Tracked {
				continue
			}
			return nil, fmt.Errorf("多个安装组件指向同一文件，已停止写入：%s", f.RelativePath)
		}
		b.seen[key] = true
		target, err := b.plan.InspectRemote(f)
		if err != nil {
			return nil, err
		}
		f.BeforeSHA256 = target.Before
		ok, err := s.prepareConflict(f, target)
		if err != nil {
			return nil, err
		}
		if ok {
			b.hasCopies = true
			prepared.files = append(prepared.files, f)
		}
	}
	return prepared, nil
}

// Confirm 职责：有复制任务时检查游戏占用并申请来源切换。使用：在第一项复制前调用。边界：没有明确确认时原版保持不变。
func (b *Batch) Confirm(ctx context.Context) error {
	if b.confirmed {
		return fmt.Errorf("安装批次已确认")
	}
	if b.hasCopies {
		if err := modownership.CheckGameNotRunning(b.plan.Root); err != nil {
			return err
		}
	}
	if err := b.plan.Apply(ctx); err != nil {
		return err
	}
	b.confirmed = true
	return nil
}

// Copy 职责：复制已确认的组件、保存会话并释放明确授权的旧记录。使用：按组件顺序调用。边界：调用方负责整个主包的失败恢复。
func (p *Prepared) Copy() ([]installplan.File, error) {
	if p == nil || !p.batch.confirmed || p.copied {
		return nil, fmt.Errorf("安装计划尚未确认或已执行")
	}
	p.copied = true
	s := p.session
	if err := modownership.CheckRoot(s.root); err != nil {
		return nil, err
	}
	for i, f := range p.files {
		if err := s.copyPlannedFile(i, len(p.files), f); err != nil {
			s.rollback()
			return nil, err
		}
	}
	if err := s.releaseOverwrittenRecords(); err != nil {
		s.rollback()
		return nil, err
	}
	return s.installableFiles, nil
}
