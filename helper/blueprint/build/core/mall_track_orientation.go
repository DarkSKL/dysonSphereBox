package build

// 文件职责：在路线占位索引建立前，对无分支且同料的机侧轨选择进出方向。机器及其臂不移动，
// 物料顺序始终先经过全部生产端再到消费端，最终路线再沿实体 output 指针重建。

import "math"

func (b *builder) orientMallTracks(nets []*periodicNetwork) {
	if b.policy == nil || !b.policy.nodePacking || !b.policy.logistics.mallCells {
		return
	}
	b.orientIndependentPeriodicTracks(nets)
}

// orientMallGradeHeads 职责：把单供单需的反向短接移到生产带的另一端。
// 使用：只在未启动共轨择向的地面单元、接线和登记占位之前运行。
// 边界：两处取放点始终不动。指定端口、原料入口、边界出口、偏移取放和分支保持原状。
func (b *builder) orientMallGradeHeads(nets []*periodicNetwork) bool {
	if !b.setting.DisableVerticalBelts || b.policy == nil || b.policy.mode != 1 || b.policy.nodePacking || !b.policy.logistics.mallCells {
		return false
	}
	var selected []*periodicNetwork
	for _, net := range nets {
		if net.key.boundary != 0 || net.head != nil || net.tower != nil || net.stops != nil || len(net.routes) != 1 || len(net.taps[0]) != 1 || len(net.taps[1]) != 1 {
			continue
		}
		src, dst := net.taps[0][0], net.taps[1][0]
		if src.arm == nil || dst.arm == nil || src.sample == nil || src.tip == nil || dst.tip == nil || dst.sample == nil ||
			src.arm.output != src.sample || src.arm.record.OutputOffset != 0 || dst.arm.input != dst.sample || dst.arm.record.InputOffset != 0 ||
			src.arm.densityCargo.enabled || dst.arm.densityCargo.enabled || src.sample.output != src.tip || src.tip.output != nil ||
			dst.tip.output != dst.sample || src.sample.a.z != src.tip.a.z || src.tip.a.z != dst.tip.a.z {
			continue
		}
		if gradeJoinReturns(src.sample.a, src.tip.a, dst.tip.a) && periodicDistance(src.sample.a, dst.tip.a) < periodicDistance(src.tip.a, dst.tip.a) {
			selected = append(selected, net)
		}
	}
	if len(selected) == 0 {
		return false
	}
	b.orientIndependentPeriodicTracks(selected)
	for _, net := range selected {
		if len(net.stops) == 2 && net.stops[0][1] == net.taps[0][0].sample {
			return true
		}
	}
	return false
}

// orientIndependentPeriodicTracks 只反转无分支、无塔接头的真实同料段。
func (b *builder) orientIndependentPeriodicTracks(nets []*periodicNetwork) {
	previous := make(map[*placed]int)
	for _, p := range b.all {
		if surfaceIsBelt(p.record.ItemID) && p.output != nil && surfaceIsBelt(p.output.record.ItemID) {
			previous[p.output]++
		}
	}
	for _, net := range nets {
		net.stops = periodicNetworkStops(net)
		if len(net.stops) < 2 {
			continue
		}
		segment := make([][]*placed, len(net.stops))
		for i, stop := range net.stops {
			first, last := stop[0], stop[1]
			if first == last || first == net.head || last == net.head || previous[first] != 0 || last.output != nil {
				continue
			}
			for p := first; p != nil && surfaceIsBelt(p.record.ItemID) && p.input == nil; p = p.output {
				if p != first && previous[p] != 1 {
					break
				}
				segment[i] = append(segment[i], p)
				if p == last {
					break
				}
			}
			if n := len(segment[i]); n < 2 || segment[i][n-1] != last {
				segment[i] = nil
			}
		}
		type state struct {
			cost  float64
			prior int
		}
		best := make([][2]state, len(net.stops))
		if segment[0] == nil {
			best[0][1].cost = math.Inf(1)
		}
		for i := 1; i < len(net.stops); i++ {
			for turn := range 2 {
				s := state{cost: math.Inf(1)}
				if turn == 0 || segment[i] != nil {
					to := net.stops[i][turn].a
					for prior := range 2 {
						from := net.stops[i-1][1-prior].a
						d := best[i-1][prior].cost + periodicDistance(from, to)
						if d < s.cost {
							s = state{d, prior}
						}
					}
				}
				best[i][turn] = s
			}
		}
		turn := 0
		last := best[len(best)-1]
		if last[1].cost < last[0].cost {
			turn = 1
		}
		for i := len(best) - 1; i >= 0; i-- {
			if turn == 1 {
				reverse(segment[i])
				stop := net.stops[i]
				net.stops[i] = [2]*placed{stop[1], stop[0]}
			}
			turn = best[i][turn].prior
		}
	}
}
