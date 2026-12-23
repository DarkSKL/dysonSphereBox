package main

// 文件职责：提供 MCP 工具注册代码生成器的命令行入口。
// 使用：由 service/agent/generate.go 的 go:generate 指令调用；边界：只读取 Agent 与业务包 Go 源码并写入生成文件。
// 边界：不访问数据库、配置或网络，不参与运行期逻辑。

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

// main 职责：解析命令行参数并执行生成流程。
// 使用：go run ./cmd/mcpgen；边界：失败时输出诊断并以非零状态退出，不修改既有输出文件。
func main() {
	dir := flag.String("dir", ".", "Agent 包目录")
	pkg := flag.String("pkg", "agent", "生成文件的包名")
	out := flag.String("out", "zz_mcp_tools.gen.go", "输出文件名或绝对路径")
	contractDirs := flag.String("contract-dirs", "", "逗号分隔的业务包目录，工具契约从这些目录的 @MCP 注释读取")
	flag.Parse()

	opts := options{dir: *dir, pkg: *pkg, out: *out}
	for _, part := range strings.Split(*contractDirs, ",") {
		if name := strings.TrimSpace(part); name != "" {
			opts.contractDirs = append(opts.contractDirs, name)
		}
	}
	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
