package winprocess

// 文件职责：封装 Windows 进程查询、无头进程筛选以及游戏进程匹配的公共能力。
// 使用：无头服务和端口探测读取进程，模组写入前检查当前游戏目录是否正在使用。
// 边界：只读取系统进程输出，不启动、停止或修改任何进程；查询失败时按未运行处理。

import (
	"DysonSphereBox/utils/dysonsphere"
	"DysonSphereBox/utils/wincommand"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// gameProcessState 职责：保存一次游戏目录占用查询的结果。使用：短时批量操作复用。边界：过期即重新查询。
type gameProcessState struct {
	// running 职责：保存游戏或本地服务器占用结果。使用：同目录快速检查。边界：查询失败视为未运行。
	running bool
	// expires 职责：限制检测结果有效期。使用：命中前检查。边界：过期不可复用。
	expires time.Time
}

// gameProcesses 职责：按规范目录合并并发进程查询。使用：仅用于写入前的占用检查。边界：不影响服务器实时状态和端口查询。
var gameProcesses = struct {
	sync.Mutex
	// byDir 职责：按规范路径隔离不同游戏副本。使用：持锁读取与更新。边界：新查询时清理过期项。
	byDir map[string]gameProcessState
}{byDir: make(map[string]gameProcessState)}

// listGameProcesses 职责：提供占用检查专用的进程枚举入口。使用：测试时替换为本地样本。边界：不改变无头服务的实时查询。
var listGameProcesses = ListProcesses

// IsGameProcessRunning 职责：检查当前游戏本体或本地无头服务器是否占用同一目录。
// 使用：模组文件变更前调用。边界：查询失败按未运行处理，两秒内按目录复用结果，不依赖启动参数。
func IsGameProcessRunning(gameDir string) bool {
	key := normalizeWindowsPathForCompare(gameDir)
	if !filepath.IsAbs(key) {
		return false
	}
	gameProcesses.Lock()
	defer gameProcesses.Unlock()
	now := time.Now()
	if cached, ok := gameProcesses.byDir[key]; ok && now.Before(cached.expires) {
		return cached.running
	}
	for dir, cached := range gameProcesses.byDir {
		if !now.Before(cached.expires) {
			delete(gameProcesses.byDir, dir)
		}
	}
	running := false
	if processes, err := listGameProcesses(dysonsphere.ExeName); err == nil {
		for _, process := range processes {
			if matchesGameExecutable(process, key, dysonsphere.ExeName) {
				running = true
				break
			}
		}
	}
	gameProcesses.byDir[key] = gameProcessState{running: running, expires: time.Now().Add(2 * time.Second)}
	return running
}

// Process 表示 Windows 命令查询到的目标进程信息。
// 职责：承载 PID、命令行、可执行路径与创建时间，供无头进程筛选和游戏端口探测共用。
// 使用：ListProcesses 解析 PowerShell 输出后返回给 headless 与 gameport。
// 边界：只在 Windows 命令输出解析中使用；ExecutablePath 可能因权限不足为空。
type Process struct {
	// CreatedAt 职责：记录进程创建时间；使用：计算真实运行时长；边界：读取不到时为零。
	CreatedAt int64 `json:"CreatedAt"`
	// ProcessID 职责：记录进程 ID；使用：返回给上层用于展示或停止流程；边界：0 表示无效进程。
	ProcessID int `json:"ProcessId"`
	// CommandLine 职责：记录进程命令行；使用：判断是否包含无头服务器启动参数；边界：权限不足时可能为空。
	CommandLine string `json:"CommandLine"`
	// ExecutablePath 职责：记录进程可执行文件路径；使用：校验是否属于当前游戏目录；边界：路径可能为空或未规范化。
	ExecutablePath string `json:"ExecutablePath"`
}

// FindDysonSphereHeadlessProcess 查找当前游戏目录下的无头服务器进程。
// 职责：在目标游戏进程列表中筛选带无头参数且路径匹配的进程。
// 使用：headless.InspectHeadlessEnvironment 生成进程状态时传入游戏目录、进程名和服务器参数。
// 边界：查询失败时返回未运行，不向上抛出错误影响状态刷新。
// 逻辑流：1. 查询 Windows 进程列表 => 2. 过滤无头启动参数 => 3. 比较可执行路径或命令行路径 => 4. 返回首个有效 PID。
func FindDysonSphereHeadlessProcess(gameDir string, processName string, serverArgument string) (int, bool) {
	id, running, _ := InspectHeadlessProcess(gameDir, processName, serverArgument)
	return id, running
}

// InspectHeadlessProcess 职责：读取无头进程 PID 与运行秒数；使用：开服状态采样；边界：查询失败返回未运行，创建时间未知时秒数为零。
func InspectHeadlessProcess(gameDir string, processName string, serverArgument string) (int, bool, int64) {
	processes, err := ListProcesses(processName)
	if err != nil {
		return 0, false, 0
	}

	for _, process := range processes {
		if !isHeadlessProcessForGameDir(process, gameDir, processName, serverArgument) {
			continue
		}
		if process.ProcessID > 0 {
			seconds := int64(0)
			if process.CreatedAt > 0 {
				seconds = max(int64(0), time.Now().Unix()-process.CreatedAt)
			}
			return process.ProcessID, true, seconds
		}
	}

	return 0, false, 0
}

// ListProcesses 查询系统中的目标进程。
// 职责：通过 PowerShell CIM 获取 PID、命令行、可执行路径和创建时间。
// 使用：headless 筛选无头服务器进程；gameport 探测游戏进程及其安装目录。
// 边界：没有进程时返回空切片；输出可能是数组或单对象；命令失败时返回错误。
func ListProcesses(processName string) ([]Process, error) {
	command := `$items = Get-CimInstance Win32_Process -Filter "Name = '` + processName + `'" | Select-Object ProcessId,CommandLine,ExecutablePath,@{Name='CreatedAt';Expression={([DateTimeOffset]$_.CreationDate).ToUnixTimeSeconds()}}; if ($null -eq $items) { '[]' } else { $items | ConvertTo-Json -Compress }`
	output, err := wincommand.Output("powershell", "-NoProfile", "-Command", command)
	if err != nil {
		return nil, err
	}

	trimmedOutput := strings.TrimSpace(string(output))
	if trimmedOutput == "" || trimmedOutput == "null" {
		return []Process{}, nil
	}

	var processes []Process
	if strings.HasPrefix(trimmedOutput, "[") {
		if err := json.Unmarshal([]byte(trimmedOutput), &processes); err != nil {
			return nil, err
		}
		return processes, nil
	}

	var process Process
	if err := json.Unmarshal([]byte(trimmedOutput), &process); err != nil {
		return nil, err
	}

	return []Process{process}, nil
}
