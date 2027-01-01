package quant

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// TestFlowRepeatKeyChecksSignedZeroAndNetRates 防止把恰好等于零的配置或不同的消耗复用为同一生产流。
func TestFlowRepeatKeyChecksSignedZeroAndNetRates(t *testing.T) {
	a := Production{RecipeID: 1, MachineCount: 32, Inputs: []ItemRate{{ItemID: 1001, RatePerMinute: 960}}}
	b := a
	b.Inputs = append([]ItemRate(nil), a.Inputs...)
	if !sameFlowProduction(a, b) {
		t.Fatal("同一额定前块未识别")
	}
	b.Inputs[0].RatePerMinute = math.Nextafter(a.Inputs[0].RatePerMinute, math.Inf(1))
	if sameFlowProduction(a, b) {
		t.Fatal("不同净流共享回执")
	}
	b = a
	b.RoundingMargin = math.Copysign(0, -1)
	if sameFlowProduction(a, b) {
		t.Fatal("有符号生产标量共享回执")
	}
}

// BenchmarkR12SplitFlow 重放确切的万糖施工分块，无需启动整单或桌面。
func BenchmarkR12SplitFlow(b *testing.B) {
	path := os.Getenv("DSBOX_R12_CONTRACT")
	if path == "" {
		b.Skip("未指定真实 R12 合同")
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	var fixture struct {
		Plan Result `json:"plan"`
	}
	if err = json.Unmarshal(blob, &fixture); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := BuildFlowGraphContext(context.Background(), fixture.Plan); err != nil {
			b.Fatal(err)
		}
	}
}
