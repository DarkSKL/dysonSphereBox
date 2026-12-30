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
	"maps"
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
	// Balance 职责：显示充值余额；使用：保留两位小数；边界：为空表示未获取。
	Balance string `json:"balance"`
	// Bonus 职责：单列赠金；使用：只读展示；边界：不与充值余额相加。
	Bonus string `json:"bonus"`
}

// Model 职责：描述账号可用的官方模型；使用：模型列表与能力选择；边界：不包含凭证或用户信息。
type Model struct {
	// ID 职责：请求使用的模型标识；使用：模型选择和对话请求；边界：非空。
	ID string `json:"id"`
	// Name 职责：界面展示名称；使用：模型列表；边界：为空时回退 ID。
	Name string `json:"name"`
	// Description 职责：模型说明；使用：选择器提示；边界：可为空。
	Description string `json:"description"`
	// ContextWindow 职责：上下文窗口；使用：能力记录；边界：零表示未声明。
	ContextWindow int `json:"contextWindow"`
	// MaxOutputTokens 职责：最大输出令牌数；使用：请求输出上限；边界：零表示使用默认上限。
	MaxOutputTokens int `json:"maxOutputTokens"`
	// SupportedEfforts 职责：记录服务声明的可选档位；使用：选择与校验；边界：为空时不提供档位。
	SupportedEfforts []string `json:"supportedEfforts"`
	// DefaultEffort 职责：记录服务声明的默认档位；使用：默认选项与推理；边界：无有效默认值时为空。
	DefaultEffort string `json:"defaultEffort"`
}

// Manager 职责：串行化账号操作；使用：每个服务持有一个实例；边界：退出后禁止启动。
type Manager struct {
	mu        sync.Mutex
	cancel    context.CancelFunc
	closed    bool
	authCache map[string]map[string]string
}

// bridgeResult 职责：承载桥接脚本的脱敏输出；使用：各操作分派；边界：授权头仅在进程内短暂传递。
type bridgeResult struct {
	Account
	Models  json.RawMessage   `json:"models"`
	Headers map[string]string `json:"headers"`
}

// Stop 职责：停止子进程；使用：取消或退出；边界：退出后不再接收请求。
func (m *Manager) Stop(closeService bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = m.closed || closeService
	m.authCache = nil
	if m.cancel != nil {
		m.cancel()
	}
}

// HasCredentials 职责：检查是否已有绑定凭证；使用：跳过未绑定时的组件启动；边界：不校验远端有效性。
func (m *Manager) HasCredentials() bool {
	return CredentialsPresent()
}

// CredentialsPresent 职责：判断当前用户目录是否存在官方凭证文件；使用：设置回显和启动前校验；边界：只检查文件存在。
func CredentialsPresent() bool {
	dir, err := cacheDir()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "credentials.yaml"))
	return err == nil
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
	if action == "login" || action == "logout" {
		m.authCache = nil
	}
	m.mu.Unlock()
	defer func() { cancel(); m.mu.Lock(); m.cancel = nil; m.mu.Unlock() }()
	dir, err := cacheDir()
	if err != nil {
		return Account{}, errors.New("无法定位当前用户目录")
	}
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

// Models 职责：读取并返回当前账号可用模型；使用：模型管理页获取模型列表；边界：未绑定或网络失败返回明确错误。
func (m *Manager) Models() ([]Model, error) {
	if !CredentialsPresent() {
		return nil, errors.New("请先绑定 DeepSeek 账号")
	}
	ctx, dir, err := m.begin(30 * time.Second)
	if err != nil {
		return nil, err
	}
	defer m.finish()
	result, err := executeRaw(ctx, dir, []string{"models"}, nil, false)
	if ctx.Err() != nil {
		return nil, errors.New("获取模型列表超时，请稍后重试")
	}
	if err != nil {
		return nil, err
	}
	switch result.Status {
	case "connected":
		models, err := parseModelPayload(result.Models)
		if err != nil {
			return nil, err
		}
		return models, nil
	case "signed-out":
		return nil, errors.New("请先绑定 DeepSeek 账号")
	default:
		return nil, errors.New("获取 DeepSeek 模型列表失败，请检查网络或重新绑定账号")
	}
}

// Auth 职责：为固定官方接口解析临时授权头；使用：模型请求发送前；边界：仅接受官方 DeepSeek 地址且不写入日志。
func (m *Manager) Auth(endpoint string) (map[string]string, error) {
	if !validEndpoint(endpoint) {
		return nil, errors.New("DeepSeek 请求地址无效")
	}
	m.mu.Lock()
	if cached, ok := m.authCache[endpoint]; ok {
		result := maps.Clone(cached)
		m.mu.Unlock()
		return result, nil
	}
	if m.closed || m.cancel != nil {
		m.mu.Unlock()
		return nil, errors.New("DeepSeek 账号操作正在进行或应用已关闭，请稍后重试")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	m.cancel = cancel
	m.mu.Unlock()
	defer func() { cancel(); m.mu.Lock(); m.cancel = nil; m.mu.Unlock() }()
	dir, err := cacheDir()
	if err != nil {
		return nil, errors.New("无法定位当前用户目录")
	}
	if _, err := os.Stat(filepath.Join(dir, "credentials.yaml")); os.IsNotExist(err) {
		return nil, errors.New("请先绑定 DeepSeek 账号")
	}
	result, err := executeRaw(ctx, dir, []string{"auth", endpoint}, nil, false)
	if ctx.Err() != nil {
		return nil, errors.New("读取 DeepSeek 授权超时，请稍后重试")
	}
	if err != nil || result.Status != "connected" || len(result.Headers) == 0 {
		return nil, errors.New("DeepSeek 账号未绑定或授权已失效，请重新绑定账号")
	}
	headers := maps.Clone(result.Headers)
	m.mu.Lock()
	if m.authCache == nil {
		m.authCache = map[string]map[string]string{}
	}
	m.authCache[endpoint] = maps.Clone(headers)
	m.mu.Unlock()
	return headers, nil
}

// Reject 职责：在服务端拒绝令牌后清除对应缓存并通知官方组件移除凭证；使用：模型请求返回 401 时异步调用；边界：不阻塞当前请求。
func (m *Manager) Reject(endpoint string) {
	if !validEndpoint(endpoint) {
		return
	}
	m.mu.Lock()
	delete(m.authCache, endpoint)
	if m.closed || m.cancel != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	m.cancel = cancel
	m.mu.Unlock()
	defer func() { cancel(); m.mu.Lock(); m.cancel = nil; m.mu.Unlock() }()
	dir, err := cacheDir()
	if err != nil {
		return
	}
	_, _ = executeRaw(ctx, dir, []string{"reject", endpoint}, nil, false)
}

// begin 职责：占用账号操作槽位；使用：模型列表等短操作；边界：关闭或已有操作时拒绝。
func (m *Manager) begin(timeout time.Duration) (context.Context, string, error) {
	m.mu.Lock()
	if m.closed || m.cancel != nil {
		m.mu.Unlock()
		return nil, "", errors.New("账号操作正在进行或应用已关闭")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	m.cancel = cancel
	m.mu.Unlock()
	dir, err := cacheDir()
	if err != nil {
		m.finish()
		return nil, "", errors.New("无法定位当前用户目录")
	}
	return ctx, dir, nil
}

// finish 职责：释放短操作槽位；使用：begin 后的延迟清理；边界：仅清除当前操作取消函数。
func (m *Manager) finish() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.mu.Unlock()
}

// cacheDir 职责：返回固定版本运行目录；使用：组件准备与凭证定位；边界：跟随当前 Windows 用户缓存目录。
func cacheDir() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "DysonSphereBox", "dsh", "0.4.0-rc.2"), nil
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
	result, err := executeRaw(ctx, dir, []string{action}, open, action == "login")
	if err != nil {
		return Account{}, err
	}
	return result.Account, nil
}

// executeRaw 职责：读取官方组件输出的账号、模型或授权信息；使用：所有桥接动作；边界：不回显进程日志或未知响应。
func executeRaw(ctx context.Context, dir string, args []string, open func(string), install bool) (bridgeResult, error) {
	if err := prepare(ctx, dir, install); err != nil {
		return bridgeResult{}, err
	}
	commandArgs := append([]string{"bridge.mjs"}, args...)
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "node_modules", "node-win-x64", "bin", "node.exe"), commandArgs...)
	cmd.Dir = dir
	wincommand.HideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return bridgeResult{}, errors.New("无法启动 DSH 账号组件")
	}
	scanner := bufio.NewScanner(stdout)
	var result bridgeResult
	for scanner.Scan() {
		var event struct {
			bridgeResult
			URL string `json:"url"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if event.URL != "" {
			if len(args) > 0 && args[0] == "login" && validURL(event.URL) && open != nil {
				open(event.URL)
			} else {
				_ = cmd.Process.Kill()
			}
		} else if event.Status != "" {
			result = event.bridgeResult
		}
	}
	if scanner.Err() != nil {
		_ = cmd.Process.Kill()
	}
	if cmd.Wait() != nil || result.Status == "" {
		return bridgeResult{}, errors.New("DSH 账号操作未完成，请检查网络、授权状态后重试")
	}
	return result, nil
}

// validURL 职责：限制浏览器跳转；使用：登录回调前校验；边界：拒绝其他主机和用户信息。
func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "platform.deepseek.com" && u.User == nil && u.Path == "/dsh/authorize"
}

// validEndpoint 职责：限制账号授权头使用范围；使用：模型请求前校验；边界：仅允许官方 DeepSeek 推理与模型地址。
func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "api.deepseek.com" || u.User != nil {
		return false
	}
	return (u.Path == "/models" || u.Path == "/anthropic/v1/messages") && u.RawQuery == "" && u.Fragment == ""
}
