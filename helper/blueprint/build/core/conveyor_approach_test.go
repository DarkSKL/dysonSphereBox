package build

// 文件职责：验证真实端口的末段约束在前驱检查、反向连通性和完整搜索之间一致。
// 使用：构造半格回折、沿线直出和独立屏障。边界：临时的首末带段不能产生可跨接头复用的封闭证明。

import "testing"

// TestConveyorEntryProof 职责：验证只有朝内折返的最后半格被拒绝。
// 使用：同一整数终点换不同物理后缀。边界：侧向接入和零步直达保留。
func TestConveyorEntryProof(t *testing.T) {
	start, end := vector{}, vector{x: 4}
	env := transportEnvironment{maximum: end, goalProofMemo: &transportGoalProofMemo{}}
	inside := func(p vector) bool { return p.x >= 0 && p.x <= 4 && p.y == 0 && p.z == 0 }
	proofs := make(transportGoalProofs)
	bad := []vector{end, {x: 3.5}, {x: 3.5, y: -1}}
	if env.transportGoalHasApproach(t.Context(), start, end, nil, nil, inside, proofs, bad) {
		t.Fatal("最后半格需要沿原路回退")
	}
	if len(proofs) != 0 || len(env.goalProofMemo.entries) != 0 {
		t.Fatal("某一个带头的限制污染了其他带头")
	}
	for _, p := range []vector{{x: 4.5}, {x: 4, y: .5}, {x: 4, z: 1}} {
		if !env.transportGoalHasApproach(t.Context(), start, end, nil, nil, inside, proofs, []vector{end, p}) {
			t.Fatalf("误排除合法接入 %v", p)
		}
	}
	if !env.transportGoalHasApproach(t.Context(), end, end, nil, nil, inside, nil, bad) {
		t.Fatal("无需主路的端点应交给整链校验")
	}
}

// TestConveyorTemporaryBarrier 职责：核对联合反向探测沿前进方向尊重首末前缀。
// 使用：在一维走廊内暂时封住唯一通道，再移去屏障。边界：封闭区超过 64 格时也不能跨前缀缓存。
func TestConveyorTemporaryBarrier(t *testing.T) {
	start, end := vector{}, vector{x: 127}
	env := transportEnvironment{maximum: end, goalProofMemo: &transportGoalProofMemo{}}
	allowed := func(v vector) bool { return v.x >= 0 && v.x <= 127 && v.y == 0 && v.z == 0 }
	forward := newTransportSearchIndex(start, vector{}, end)
	_, slot := forward.lookup(start)
	forward.store(start, slot, &transportPathNode{point: start})
	barrier := []vector{{x: 20.5, y: -1}, {x: 20.5, y: 1}}
	for _, intent := range []*conveyorIntent{{prefix: barrier}, {barrier: barrier}} {
		if !env.transportGoalsDisconnected(t.Context(), []vector{end}, nil, nil, allowed, &forward, intent) ||
			!env.wideTransportGoalsDisconnected(t.Context(), []vector{end}, nil, nil, allowed, &forward, intent) {
			t.Fatal("遗漏走廊中的临时交叉")
		}
		if env.goalProofMemo.closed != nil || env.transportGoalsDisconnected(t.Context(), []vector{end}, nil, nil, allowed, &forward, nil) {
			t.Fatal("移去临时屏障后应能通行")
		}
	}
}
