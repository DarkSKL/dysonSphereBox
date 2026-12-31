package modownership

// 文件职责：统计已完成的备份、暂存和发布文件步骤。
// 使用：由归属计划调用可选回调；边界：不访问数据库或发送运行时事件。

import "context"

// FileProgressKind 职责：区分本次实际完成的文件操作；使用：进度回调；边界：不表达数据库提交或整个操作完成。
type FileProgressKind uint8

// 职责：区分文件进度步骤；使用：文件事务计数；边界：同一个目标可以经过多个实际步骤。
const (
	// FileProgressBackup 表示原文件已备份。
	FileProgressBackup FileProgressKind = iota
	// FileProgressStage 表示准备发布的新文件已复制到暂存区。
	FileProgressStage
	// FileProgressCopy 表示新文件已在目标位置发布。
	FileProgressCopy
	// FileProgressRemove 表示旧文件已从目标位置移出。
	FileProgressRemove
	// fileProgressKindCount 保存计数数组长度。
	fileProgressKindCount
)

// FileProgress 职责：传递本类文件和整批实际步骤的计数；使用：回调据此显示条目数和单调百分比；边界：计数抵达总量也不代表安装已经提交。
type FileProgress struct {
	// Kind 标识本次完成的实际步骤。
	Kind FileProgressKind
	// Current 记录本类已经完成的文件数量。
	Current int64
	// Total 记录整批中本类需要处理的文件数量。
	Total int64
	// BatchCurrent 记录所有类别已经完成的步骤数。
	BatchCurrent int64
	// BatchTotal 记录批次内需要完成的所有步骤数。
	BatchTotal int64
}

// fileProgressCounter 职责：维护本次文件事务计数；使用：暂存及发布循环共用；边界：无订阅时允许为 nil。
type fileProgressCounter struct {
	ctx     context.Context
	report  func(FileProgress)
	totals  [fileProgressKindCount]int64
	counts  [fileProgressKindCount]int64
	current int64
	total   int64
}

// newFileProgress 职责：按已定稿的文件变更统计步骤总量；使用：同卷暂存开始时；边界：没有文件或回调时不计数。
func newFileProgress(ctx context.Context, files []change, report func(FileProgress)) *fileProgressCounter {
	if report == nil || len(files) == 0 {
		return nil
	}
	progress := &fileProgressCounter{ctx: ctx, report: report}
	for _, file := range files {
		if file.Before != "" {
			progress.totals[FileProgressBackup]++
		}
		if file.After == "" {
			progress.totals[FileProgressRemove]++
		} else {
			progress.totals[FileProgressStage]++
			progress.totals[FileProgressCopy]++
		}
	}
	for _, total := range progress.totals {
		progress.total += total
	}
	return progress
}

// completed 职责：登记并报告一个已经成功的文件步骤；使用：复制或发布成功时；边界：取消后不再发进度，撤销阶段不调用。
func (progress *fileProgressCounter) completed(kind FileProgressKind) {
	if progress == nil || (progress.ctx != nil && progress.ctx.Err() != nil) {
		return
	}
	progress.counts[kind]++
	progress.current++
	progress.report(FileProgress{
		Kind: kind, Current: progress.counts[kind], Total: progress.totals[kind],
		BatchCurrent: progress.current, BatchTotal: progress.total,
	})
}
