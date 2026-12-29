package workflow

// 文件职责：检查从已审批内容派生新候选的依赖边界。使用：模拟几何、证明和提案的实际消费顺序。边界：不依赖特定布局或运行时间。

import "testing"

// TestReplacementInvalidatesApproval 职责：核对替换只影响子工作区，保留所有上游依赖。使用：同时检查越权替换、旧证明失效及回滚。边界：用小整数区分各个版本。
func TestReplacementInvalidatesApproval(t *testing.T) {
	key := func(name string, diag bool) ArtifactKey[int] {
		k, err := NewImmutableArtifactKey(name, func(v int) int64 { return 8 }, ArtifactOptions{Diagnostic: diag})
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	input, config := key("input", false), key("settings", false)
	geometry, proof, plan := key("geometry", false), key("proof", true), key("plan", true)
	base, err := NewInstance([]Artifact{input, config, geometry, proof, plan})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []ArtifactKey[int]{input, config} {
		if err := Seed(base, k, "", 1); err != nil {
			t.Fatal(err)
		}
	}
	run := func(w *BlueprintInstance, read []Artifact, write ArtifactKey[int], role Role, replace bool, ordinal int) error {
		spec := ToolSpec{Reads: read, Requires: read, Writes: []Artifact{write}, Provides: []Artifact{write}, Role: role, ReplacesConsumed: replace}
		if role == Validate {
			spec.Consumes = read
		}
		step, e := beginStep(w, spec, "", ordinal, "test")
		if e != nil {
			return e
		}
		if e = Stage(step, write, 2+ordinal); e != nil {
			return e
		}
		return step.commit(t.Context(), base.slots, nil)
	}
	if err = run(base, []Artifact{input}, geometry, Transform, false, -1); err != nil {
		t.Fatal(err)
	}
	if err = run(base, []Artifact{geometry}, proof, Validate, false, -1); err != nil {
		t.Fatal(err)
	}
	if err = run(base, []Artifact{proof, config}, plan, Transform, false, -1); err != nil {
		t.Fatal(err)
	}
	parent, err := base.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	child := base.clone()
	if run(child, []Artifact{plan}, geometry, Transform, false, 0) == nil {
		t.Fatal("普通写入形成循环依赖")
	}
	if run(child, []Artifact{plan}, geometry, Transform, true, -1) == nil {
		t.Fatal("顶层不允许替换")
	}
	if run(child, []Artifact{config}, geometry, Transform, true, 0) == nil {
		t.Fatal("无原图来源的替换通过")
	}
	stale := base.clone()
	stale.hasValidation = false
	if run(stale, []Artifact{plan}, geometry, Transform, true, 0) == nil {
		t.Fatal("缺少基线验收仍然替换")
	}
	if err = run(child, []Artifact{plan}, geometry, Transform, true, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = child.Freeze(); err == nil {
		t.Fatal("未重新验证就获得编码权")
	}
	current, err := child.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []ArtifactKey[int]{proof, plan} {
		if _, e := SnapshotRead(current, k, ""); e == nil {
			t.Fatal("子图复用旧版证明")
		}
		if x, e := SnapshotRead(parent, k, ""); e != nil || x != 1 {
			t.Fatal("改动了父图", e)
		}
	}
	if x, e := SnapshotRead(current, geometry, ""); e != nil || x != 2 {
		t.Fatal("新内容没有提交", e)
	}
	for _, k := range []ArtifactKey[int]{input, config} {
		fork := child.clone()
		if err := Seed(fork, k, "", 10); err != nil {
			t.Fatal(err)
		}
		if _, ok := fork.slots[slotID{geometry.def, ""}]; ok {
			t.Fatal("丢失上游依赖", k.def.name)
		}
	}
	if err = run(child, []Artifact{geometry}, proof, Validate, false, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = child.Freeze(); err != nil {
		t.Fatal(err)
	}
	if _, err = base.Freeze(); err != nil {
		t.Fatal("替换破坏独立基线", err)
	}
}
