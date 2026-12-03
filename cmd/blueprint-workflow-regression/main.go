// 文件职责：运行固定用例矩阵并逐项写入 JSONL。使用：在根目录构建后运行；边界：每次生成由独立进程执行，超时及崩溃保留在结果中。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"DysonSphereBox/helper/quant"
)

// defaultSeed 职责：固定默认样本。使用：省略 seed 时两版本共用；边界：不依赖当前时间。
const defaultSeed = 20261202

// main 职责：提供进程入口；使用：退出码 1 表示回归案例失败，2 表示工具故障；边界：失败案例写入后继续执行。
func main() { os.Exit(run()) }

// run 职责：读取参数并分派父进程或单例子进程；使用：完整批次、区间或单例；边界：标准输出只写数据行。
func run() int {
	seed := flag.Uint64("seed", defaultSeed, "随机种子")
	suite := flag.String("suite", "paired", "抽样方案：paired 为塔模式配对，mixed 为 60 组独立配置")
	first := flag.Int("from", 1, "首个用例编号")
	last := flag.Int("to", 0, "最后用例编号（包含），缺省为整批")
	timeout := flag.Duration("timeout", 45*time.Second, "单次生成超时")
	concurrency := flag.Int("candidate-concurrency", 0, "单任务候选并发上限，0 使用生产默认配置")
	output := flag.String("output", "", "JSONL 报告路径，空值使用标准输出")
	label := flag.String("label", "", "报告中的版本标签")
	child := flag.Bool("child", false, "内部参数，从标准输入读取单例")
	flag.Parse()
	if *timeout <= 0 || *concurrency < 0 || *concurrency > 10 {
		fmt.Fprintln(os.Stderr, "需要正超时及 0–10 的候选并发上限")
		return 2
	}
	if *child {
		var input caseInput
		if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if err := json.NewEncoder(os.Stdout).Encode(evaluate(input, *label, *timeout, *concurrency)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		return 0
	}
	dataset, err := quant.LoadVanillaDataset("Vanilla")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	var cases []caseInput
	switch *suite {
	case "mixed":
		cases = drawMixedCases(*seed, dataset)
	case "paired":
		for _, input := range drawCases(*seed, dataset) {
			cases = append(cases, input.withDensity("standard"), input.withDensity("dense"))
		}
	default:
		fmt.Fprintln(os.Stderr, "未知抽样方案", *suite)
		return 2
	}
	maxID := cases[len(cases)-1].ID
	if *last == 0 {
		*last = maxID
	}
	if *first < 1 || *first > *last || *last > maxID {
		fmt.Fprintf(os.Stderr, "用例范围须位于 1–%d\n", maxID)
		return 2
	}
	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	var out io.Writer = os.Stdout
	if *output != "" {
		file, err := os.Create(*output)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		defer file.Close()
		out = file
	}
	encoder := json.NewEncoder(out)
	passed, failed := 0, 0
	for _, input := range cases {
		if input.ID < *first || input.ID > *last {
			continue
		}
		row := runCase(executable, input, *label, *timeout, *concurrency)
		if err := encoder.Encode(row); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		fmt.Fprintf(os.Stderr, "%02d %-8s %-18s %-16s %.1fms towers=%d area=%.1f %s\n",
			row.Case.ID, input.Density, row.Case.Family, row.Status, row.TotalMS, row.TowerCount, row.EnvelopeAreaGrid2, row.ErrorCode)
		if row.Status == "passed" {
			passed++
		} else {
			failed++
		}
	}
	fmt.Fprintf(os.Stderr, "%d passed, %d failed\n", passed, failed)
	if failed != 0 {
		return 1
	}
	return 0
}

// runCase 职责：隔离一次请求并保存软超时、硬超时和崩溃。使用：父进程顺序运行整批；边界：等待超时只终止本工具启动的子进程。
func runCase(executable string, input caseInput, label string, timeout time.Duration, concurrency int) caseResult {
	// 量化有独立的 5 秒边界，额外留 3 秒给协作取消和报告写入。
	ctx, cancel := context.WithTimeout(context.Background(), timeout+8*time.Second)
	defer cancel()
	started := time.Now()
	row := caseResult{Case: input, Label: label, CandidateConcurrency: concurrency, TimeoutMS: milliseconds(timeout)}
	payload, err := json.Marshal(input)
	if err != nil {
		row.Status, row.Error = "harness_error", err.Error()
		return row
	}
	cmd := exec.CommandContext(ctx, executable, "-child", "-label", label, "-timeout", timeout.String(), "-candidate-concurrency", fmt.Sprint(concurrency))
	cmd.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err == nil {
		err = json.Unmarshal(stdout, &row)
		if err == nil {
			return row
		}
	}
	row.TotalMS = milliseconds(time.Since(started))
	row.Status, row.Error = "child_error", err.Error()+" "+stderr.String()
	if ctx.Err() == context.DeadlineExceeded {
		row.Status, row.ErrorCode, row.Error = "timeout", "HARNESS_HARD_TIMEOUT", "子进程超过生成、量化和取消缓冲的合计时间上限"
	}
	return row
}

// milliseconds 职责：统一报告时间单位。使用：阶段和父进程计时；边界：保持亚毫秒精度。
func milliseconds(duration time.Duration) float64 {
	return float64(duration) / float64(time.Millisecond)
}
