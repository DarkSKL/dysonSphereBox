package dsh

// 文件职责：托管盒子专用的官方 DSH 账号组件。使用：模型管理页通过 AgentService 发起操作。
// 边界：仅主动绑定时安装锁定版本，账号凭证始终由官方组件保管，不读取独立 DSH 的数据。

import (
	"DysonSphereBox/utils/wincommand"
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// files 职责：携带账号脚本和依赖清单；使用：部署到当前用户目录；边界：不内嵌凭证。
//
//go:embed bridge.mjs package.json package-lock.json
var files embed.FS

// Account 职责：提供界面快照；使用：刷新登录和钱包；边界：不含授权链接或凭证。
type Account struct {
	// Status 职责：区分登录状态；使用：控制操作入口；边界：未验证不视为连接成功。
	Status string `json:"status"`
	// Name 职责：显示账号名称；使用：绑定后展示；边界：可为空。
	Name string `json:"name"`
	// Balance 职责：显示充值余额；使用：保留精度；边界：为空表示未获取。
	Balance string `json:"balance"`
	// Bonus 职责：单列赠金；使用：只读展示；边界：不与充值余额相加。
	Bonus string `json:"bonus"`
}

// Manager 职责：串行化账号操作；使用：每个服务持有一个实例；边界：退出后禁止启动。
type Manager struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	closed bool
}

// Stop 职责：停止子进程；使用：取消或退出；边界：退出后不再接收请求。
func (m *Manager) Stop(closeService bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = m.closed || closeService
	if m.cancel != nil {
		m.cancel()
	}
}

// Run 职责：执行账号组件；使用：服务校验操作后调用；边界：只允许打开官方 HTTPS 授权页。
// 逻辑流：1. 排他启动 => 2. 按需准备运行时 => 3. 处理浏览器交接 => 4. 回收进程并返回脱敏结果。
func (m *Manager) Run(action string, open func(string)) (Account, error) {
	m.mu.Lock()
	if m.closed || m.cancel != nil {
		m.mu.Unlock()
		return Account{}, errors.New("账号操作正在进行或应用已关闭")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	m.cancel = cancel
	m.mu.Unlock()
	defer func() { cancel(); m.mu.Lock(); m.cancel = nil; m.mu.Unlock() }()
	root, err := os.UserCacheDir()
	if err != nil {
		return Account{}, errors.New("无法定位当前用户目录")
	}
	dir := filepath.Join(root, "DysonSphereBox", "dsh", "0.4.0-rc.2")
	if action == "status" {
		if _, err := os.Stat(filepath.Join(dir, "credentials.yaml")); os.IsNotExist(err) {
			return Account{Status: "signed-out"}, nil
		}
	}
	result, err := execute(ctx, dir, action, open)
	if ctx.Err() != nil {
		return Account{}, errors.New("DSH 操作已取消或超时，请刷新账号状态")
	}
	return result, err
}

// prepare 职责：准备固定版本运行环境；使用：首次登录时通过本机 npm 安装；边界：禁用安装脚本且不修改全局 Node。
func prepare(ctx context.Context, dir string, install bool) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建 DSH 目录")
	}
	for _, name := range []string{"package.json", "package-lock.json", "bridge.mjs"} {
		data, err := files.ReadFile(name)
		if err != nil || os.WriteFile(filepath.Join(dir, name), data, 0600) != nil {
			return errors.New("无法写入 DSH 运行文件")
		}
	}
	marker := filepath.Join(dir, "ready")
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	if !install {
		return errors.New("请重新绑定以安装 DSH 组件")
	}
	node, err := exec.LookPath("node.exe")
	if err != nil {
		return errors.New("请先安装带 npm 的 Node.js，再绑定 DeepSeek")
	}
	npm := filepath.Join(filepath.Dir(node), "node_modules", "npm", "bin", "npm-cli.js")
	if _, err := os.Stat(npm); err != nil {
		return errors.New("未找到 Node.js 配套的 npm，请检查安装")
	}
	cmd := exec.CommandContext(ctx, node, npm, "ci", "--ignore-scripts", "--no-fund", "--no-audit", "--registry=https://registry.npmjs.org")
	cmd.Dir = dir
	wincommand.HideWindow(cmd)
	if cmd.Run() != nil {
		return errors.New("DSH 组件安装失败，请检查 npm 网络和 Windows x64 环境后重试")
	}
	return os.WriteFile(marker, nil, 0600)
}

// execute 职责：读取官方组件的逐行输出；使用：登录和状态管理；边界：不回显进程日志或未知响应。
func execute(ctx context.Context, dir, action string, open func(string)) (Account, error) {
	if err := prepare(ctx, dir, action == "login"); err != nil {
		return Account{}, err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "node_modules", "node-win-x64", "bin", "node.exe"), "bridge.mjs", action)
	cmd.Dir = dir
	wincommand.HideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return Account{}, errors.New("无法启动 DSH 账号组件")
	}
	scanner := bufio.NewScanner(stdout)
	var result Account
	for scanner.Scan() {
		var event struct {
			Account
			URL string `json:"url"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if event.URL != "" {
			if action == "login" && validURL(event.URL) {
				open(event.URL)
			} else {
				_ = cmd.Process.Kill()
			}
		} else if event.Status != "" {
			result = event.Account
		}
	}
	if scanner.Err() != nil {
		_ = cmd.Process.Kill()
	}
	if cmd.Wait() != nil || result.Status == "" {
		return Account{}, errors.New("DSH 账号操作未完成，请检查网络、授权状态后重试")
	}
	return result, nil
}

// validURL 职责：限制浏览器跳转；使用：登录回调前校验；边界：拒绝其他主机和用户信息。
func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "platform.deepseek.com" && u.User == nil && u.Path == "/dsh/authorize"
}
