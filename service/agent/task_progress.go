package agent

// 文件职责：把工厂生成引擎的阶段事件合并节流为蓝图任务的 working.statusMessage。
// 使用：runBlueprintGeneration 通过 Factory.GenerateObserved 接入；边界：回调仅非阻塞写通道，不传递预览建筑或蓝图文本。

import (
	"sync"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	agentToolkit "DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/helper/blueprint/build"
)

// startBlueprintProgress 启动进度合并 goroutine。
// 使用：runBlueprintGeneration；边界：返回的 observe 可在引擎回调中同步调用且不阻塞；stop 幂等并在生成结束时释放 goroutine。
func (s *AgentService) startBlueprintProgress(taskID string) (func(build.Progress), func()) {
	updates := make(chan build.Progress, 1)
	done := make(chan struct{})
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() { close(done) })
	}
	observe := func(progress build.Progress) {
		if progress.Message == "" {
			return
		}
		// 只保留最新阶段事件，慢消费者不会阻塞生成。
		select {
		case updates <- progress:
		default:
			select {
			case <-updates:
			default:
			}
			select {
			case updates <- progress:
			default:
			}
		}
	}
	go func() {
		interval := time.Duration(agentConstant.BlueprintProgressThrottleMs) * time.Millisecond
		var pending *build.Progress
		var lastEmit time.Time
		var timer *time.Timer
		var timerC <-chan time.Time
		stopTimer := func() {
			if timer != nil {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer = nil
				timerC = nil
			}
		}
		emit := func(progress build.Progress) {
			message := formatBlueprintProgress(progress)
			if message == "" {
				return
			}
			changed := s.tasks.update(taskID, func(task *blueprintTask) {
				if task.Status != agentConstant.TaskRunning {
					return
				}
				task.Message = message
			})
			if changed {
				lastEmit = time.Now()
				s.emitTaskUpdated(taskID)
			}
		}
		for {
			select {
			case <-done:
				stopTimer()
				return
			case progress := <-updates:
				if progress.Kind != "" && progress.Kind != build.ProgressKindPhase {
					continue
				}
				now := time.Now()
				if lastEmit.IsZero() || now.Sub(lastEmit) >= interval {
					stopTimer()
					pending = nil
					emit(progress)
					continue
				}
				copied := progress
				pending = &copied
				if timer == nil {
					timer = time.NewTimer(interval - now.Sub(lastEmit))
					timerC = timer.C
				}
			case <-timerC:
				timer = nil
				timerC = nil
				if pending != nil {
					emit(*pending)
					pending = nil
				}
			}
		}
	}()
	return observe, stop
}

// formatBlueprintProgress 将引擎阶段事件转换为任务状态文本。
// 使用：节流进度更新；边界：仅包含阶段说明与计数，不包含预览数据，最长 200 字。
func formatBlueprintProgress(progress build.Progress) string {
	message := progress.Message
	if message == "" {
		return ""
	}
	if progress.Total > 0 {
		message = agentToolkit.Shorten(message, 160) + "（" + itoa(progress.Current) + "/" + itoa(progress.Total) + "）"
	}
	return agentToolkit.Shorten(message, 200)
}

// itoa 将非负整数转换为十进制文本，避免进度格式化引入额外依赖。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	index := len(buf)
	for value > 0 {
		index--
		buf[index] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		index--
		buf[index] = '-'
	}
	return string(buf[index:])
}
