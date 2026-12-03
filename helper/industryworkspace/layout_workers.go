package industryworkspace

// 文件职责：选择施工核验工位；边界：低档、预算受限、采集及改善沿用原工位。

import "DysonSphereBox/helper/industryplan"

// configureLayoutWorkers 保留原基础工位，仅在足够的 Go P 上扩展初次施工派工。
func configureLayoutWorkers(world *industryplan.World, profile string, limited bool, parallelism int) {
	if profile == "low" || limited {
		return
	}
	world.LayoutWorkers = min(4, parallelism/4)
	if parallelism >= 16 {
		world.LayoutVerificationWorkers = 8
	}
}
