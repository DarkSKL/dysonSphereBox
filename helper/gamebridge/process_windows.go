package gamebridge

// 文件职责：使用原生 Win32 快照查找普通 DSPGAME.exe。
// 使用：未连接时由 nativeDetector 低频调用。边界：不启动外部程序，不申请进程内存读取或写入权限。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"DysonSphereBox/utils/dysonsphere"
	"golang.org/x/sys/windows"
)

// runningGames 职责：遍历进程快照；使用：只对同名候选打开受限查询句柄；边界：无法核实参数的进程不会被当成普通客户端。
func runningGames(ctx context.Context) ([]gameProcess, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var games []gameProcess
	var problem error
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if entry.ExeFile[len(dysonsphere.ExeName)] != 0 || !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), dysonsphere.ExeName) {
			continue
		}
		game, headless, queryErr := inspectProcess(entry.ProcessID)
		if queryErr != nil {
			problem = fmt.Errorf("无法核实游戏进程 %d 是否为无头服：%w", entry.ProcessID, queryErr)
			continue
		}
		if !headless {
			games = append(games, game)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	if len(games) != 0 {
		problem = nil
	}
	return games, problem
}

// inspectProcess 职责：从同一句柄读取映像与启动标识；使用：过滤 Nebula 服务器；边界：映像路径不可用时允许回退配置目录，命令行读取失败则拒绝推测。
func inspectProcess(pid uint32) (gameProcess, bool, error) {
	game := gameProcess{pid: pid}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return game, false, err
	}
	defer windows.CloseHandle(handle)
	var image [32768]uint16
	n := uint32(len(image))
	if windows.QueryFullProcessImageName(handle, 0, &image[0], &n) == nil && n > 0 {
		game.dir = filepath.Dir(windows.UTF16ToString(image[:n]))
	}
	// 只解析内核写回的本地 UTF-16 副本。核对头部与长度后直接切片，不从整数地址重建指针。
	var command struct {
		header windows.NTUnicodeString
		text   [32768]uint16
	}
	var size uint32
	err = windows.NtQueryInformationProcess(handle, windows.ProcessCommandLineInformation, unsafe.Pointer(&command), uint32(unsafe.Sizeof(command)), &size)
	if err != nil {
		return game, false, err
	}
	length := command.header.Length
	if command.header.Buffer != &command.text[0] || length == 0 || length%2 != 0 || size < uint32(unsafe.Sizeof(command.header))+uint32(length) {
		return game, false, errors.New("进程参数格式无效")
	}
	argv, err := windows.DecomposeCommandLine(windows.UTF16ToString(command.text[:length/2]))
	if err != nil || len(argv) == 0 {
		return game, false, errors.New("进程参数无法解析")
	}
	return game, isHeadless(argv[1:]), nil
}

// isHeadless 职责：按完整参数识别服务器；使用：匹配盒子启动器与手动启动；边界：路径或存档名中的局部字符串不参与判断。
func isHeadless(args []string) bool {
	var batch, noGraphics bool
	for _, arg := range args {
		key, _, _ := strings.Cut(strings.ToLower(arg), "=")
		switch key {
		case "-nebula-server", "--nebula-server":
			return true
		case "-batchmode":
			batch = true
		case "-nographics":
			noGraphics = true
		}
	}
	return batch && noGraphics
}
