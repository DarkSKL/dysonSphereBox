package workflowjournal

// 文件职责：核对同步登记与冻结实例共享。使用：通过真实生成入口捕获本次计划，随即终止，不执行算法。
// 边界：不依赖指纹常量、耗时或垃圾回收时序，不从当前配置补写历史图。

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/workflow"
)

// loadedSource 职责：取得生成器实际装载的冻结来源。使用：仅供本组测试。边界：旧回调被新回调覆盖，装载失败不能冒充成功。
func loadedSource(t *testing.T) workflow.DescriptionSource {
	t.Helper()
	t.Setenv("DSBOX_BLUEPRINT_WORKFLOWS", "")
	var got workflow.DescriptionSource
	stop := errors.New("止于装载")
	ctx := build.WithWorkflowStart(t.Context(), func(workflow.PlanDescription) error {
		return errors.New("错误地调用了旧回调")
	})
	ctx = build.WithWorkflowSource(ctx, func(s workflow.DescriptionSource) error {
		got = s
		return stop
	})
	if _, err := build.Generate(ctx, build.Request{}); !errors.Is(err, stop) {
		t.Fatalf("装载回调没有按预期终止 %v", err)
	}
	return got
}

// TestBindActualSource 职责：验证仅可信实例可以跳过展开，且并发任务共享一份字节。使用：加入同指纹伪图和五个真实任务。
// 边界：日志只接收实际图，独立任务身份、上限和保留时间不能相互替代。
func TestBindActualSource(t *testing.T) {
	source := loadedSource(t)
	key, fp := source.Identity()
	key2, fp2 := loadedSource(t).Identity()
	if key == (workflow.DescriptionKey{}) || key != key2 || fp == "" || fp != fp2 {
		t.Fatal("内置计划身份不稳定")
	}
	now := time.Unix(0, 0)
	s := &Store{now: func() time.Time { return now }}
	defer s.Close()
	fake, err := s.Start("fake", workflow.PlanDescription{Fingerprint: fp, ID: "forged"})
	if err != nil {
		t.Fatal(err)
	}
	var writers []*Writer
	for i := 0; i < 5; i++ {
		w, e := s.Reserve(fmt.Sprint(i))
		if e != nil {
			t.Fatal(e)
		}
		writers = append(writers, w)
	}
	if err = writers[0].BindSource(source); err != nil {
		t.Fatal(err)
	}
	first := writers[0].entry
	if first.source != key || len(first.graph) == 0 || s.Snapshot("0").Graph.ID == "forged" {
		t.Fatal("外部描述冒充真实计划")
	}
	done := make(chan error, len(writers)-1)
	for _, w := range writers[1:] {
		go func() { done <- w.BindSource(source) }()
	}
	for range writers[1:] {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	if s.bytes != len(first.graph)+len(fake.entry.graph) {
		t.Fatal("重复计算或漏计共享图字节")
	}
	for _, w := range writers {
		if w.entry.source != key || &w.entry.graph[0] != &first.graph[0] || w.BindSource(source) == nil {
			t.Fatal("错误复用或重复登记")
		}
		if err = w.Finish("succeeded", "OK", ""); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(s.limits.TTL)
	if s.Snapshot("0").Code != "expired" || s.bytes != len(fake.entry.graph) || writers[0].BindSource(source) == nil {
		t.Fatal("任务过期后保留了图或写入能力")
	}
}

// TestSourceAdmission 职责：核对空来源、容量不足和关闭。使用：真实计划与单字节预算。边界：跟踪不可用必须保留诊断，不得绕过容量。
func TestSourceAdmission(t *testing.T) {
	s, err := New(Limits{MaxGraphBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for code, source := range map[string]workflow.DescriptionSource{"invalid_argument": {}, "capacity": loadedSource(t)} {
		w, e := s.Reserve(code)
		if e != nil {
			t.Fatal(e)
		}
		if w.BindSource(source) == nil || w.entry.trackingCode != code || len(w.entry.graph) != 0 || s.bytes != 0 {
			t.Fatal("未按预算或来源拒绝", code)
		}
	}
	pending, err := s.Reserve("closed")
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if pending.BindSource(loadedSource(t)) == nil || s.bytes != 0 {
		t.Fatal("已关闭的日志重新接收图")
	}
}
