package main

// 文件职责：提供 MCP 工具注册代码生成器的命令行入口。
// 使用：由 service/agent/generate.go 的 go:generate 指令调用；边界：只读取指定目录 Go 源码并写入生成文件。
// 边界：不访问数据库、配置或网络，不参与运行期逻辑。

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

// main 解析命令行参数并执行生成流程。
// 使用：go run ./cmd/mcpgen；边界：失败时输出诊断并以非零状态退出，不修改既有输出文件。
func main() {
	dir := flag.String("dir", ".", "待扫描的 Go 包目录")
	pkg := flag.String("pkg", "agent", "生成文件的包名")
	out := flag.String("out", "zz_mcp_tools.gen.go", "输出文件名或绝对路径")
	order := flag.String("order", "", "逗号分隔的源文件顺序，未列出的文件按文件名排序追加")
	flag.Parse()

	var orderFiles []string
	if trimmed := strings.TrimSpace(*order); trimmed != "" {
		for _, part := range strings.Split(trimmed, ",") {
			if name := strings.TrimSpace(part); name != "" {
				orderFiles = append(orderFiles, name)
			}
		}
	}
	opts := options{dir: *dir, pkg: *pkg, out: *out, order: orderFiles}
	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
