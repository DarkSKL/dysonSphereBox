package localmodel

// 文件职责：串行管理单个 GGUF 引擎与临时连接。使用：Agent 会话借用连接，设置页查询或卸载。边界：不持久化端口和密钥，不启动对外服务。

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"DysonSphereBox/helper/agent/llm"
)

// Manager 管理同一盒子的引擎实例，零值可用，退出后禁止再次启动。
type Manager struct {
	mu                  sync.Mutex
	proc                *process
	cfg                 llm.Config
	backend, preference string
	cancel              context.CancelFunc
	done                chan struct{}
	users               int
	closed              bool
	installing          bool
	transferID          string
	bytes               atomic.Int64
}

// Transfer 返回安装标志与已读取字节数，仅供设置页进度展示。
func (m *Manager) Transfer() (bool, int64, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.installing, m.bytes.Load(), m.transferID
}

// Backend 规范化后端配置，供保存与加载共用，空值使用自动选择。
func Backend(value string) (string, error) {
	switch value {
	case "", "auto":
		return "auto", nil
	case "cpu", "cuda", "vulkan":
		return value, nil
	}
	return "", errors.New("未知推理后端")
}

// Status 获取当前模型和后端，供设置页回显，异常退出时回收句柄。
func (m *Manager) Status() (string, string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc != nil && !m.proc.alive() {
		m.clear()
	}
	return m.cfg.Model, m.backend, m.done != nil
}

// clear 在持锁时回收当前引擎，调用方保证没有新会话并发进入。
func (m *Manager) clear() {
	if m.proc != nil {
		m.proc.close()
	}
	m.proc = nil
	m.cfg = llm.Config{}
	m.backend = ""
}

// Stop 取消加载并清理作业，手动卸载时保护运行中的对话，退出时强制回收。
func (m *Manager) Stop(shutdown bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if shutdown {
		m.closed = true
	}
	if !shutdown && m.users > 0 {
		return errors.New("请先停止本地对话")
	}
	if m.done != nil {
		installing := m.installing
		done := m.done
		m.cancel()
		m.mu.Unlock()
		<-done
		m.mu.Lock()
		if installing && !shutdown {
			return nil
		}
		if !shutdown && (m.users > 0 || m.done != nil) {
			return errors.New("引擎正在使用中")
		}
	}
	m.clear()
	return nil
}

// Release 结束一次借用，供会话退出时调用，不主动卸载模型。
func (m *Manager) Release() { m.mu.Lock(); m.users--; m.mu.Unlock() }

// Acquire 延迟加载并借出连接，调用成功须配对 Release，不打断正在运行的其他模型。
func (m *Manager) Acquire(ctx context.Context, root, model, preference string) (llm.Config, error) {
	var zero llm.Config
	pref, err := Backend(preference)
	if err != nil {
		return zero, err
	}
	if err = CheckModel(root, model); err != nil {
		return zero, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return zero, errors.New("盒子正在退出")
	}
	if m.done != nil {
		return zero, errors.New("本地引擎正在加载或安装，请稍后再试")
	}
	if m.proc != nil && m.proc.alive() && m.cfg.Model == model && m.preference == pref {
		m.users++
		return m.cfg, nil
	}
	if m.users > 0 {
		return zero, errors.New("请先停止其他本地对话")
	}
	m.clear()
	m.done = make(chan struct{})
	ctx, m.cancel = context.WithTimeout(ctx, 5*time.Minute)
	m.mu.Unlock()
	p, cfg, backend, err := start(ctx, root, model, pref)
	m.mu.Lock()
	defer close(m.done)
	m.done = nil
	defer m.cancel()
	if err != nil {
		return zero, err
	}
	if ctx.Err() != nil || m.closed {
		p.close()
		return zero, context.Canceled
	}
	m.proc, m.cfg, m.backend, m.preference = p, cfg, backend, pref
	m.users++
	return cfg, nil
}

// start 按选择顺序尝试后端，供首次加载使用，手动模式不自动回退。
func start(ctx context.Context, root, model, pref string) (*process, llm.Config, string, error) {
	order := BackendOrder(pref)
	var failures []string
	for _, backend := range order {
		if ctx.Err() != nil {
			return nil, llm.Config{}, "", ctx.Err()
		}
		if !installedBackend(root, backend) {
			failures = append(failures, backend+"：未安装引擎")
			continue
		}
		p, cfg, err := startOne(ctx, root, model, backend)
		if err == nil {
			return p, cfg, backend, nil
		}
		failures = append(failures, backend+"："+err.Error())
	}
	return nil, llm.Config{}, "", errors.New(strings.Join(failures, "；"))
}

// startOne 创建独立回环连接并验证模型别名，加载失败时先关闭作业再返回。
func startOne(ctx context.Context, root, model, backend string) (*process, llm.Config, error) {
	var zero llm.Config
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, zero, err
	}
	port := fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	cfg := llm.Config{Model: model, BaseURL: "http://127.0.0.1:" + port + "/v1", APIKey: rand.Text(), TimeoutSeconds: 600}
	args := []string{"--model", filepath.Join(root, "models", model), "--alias", model, "--host", "127.0.0.1", "--port", port, "--api-key", cfg.APIKey, "--ctx-size", "32768", "--parallel", "1", "--jinja", "--no-webui"}
	if backend == "cpu" {
		args = append(args, "-ngl", "0")
	} else {
		device := map[string]string{"cuda": "CUDA0", "vulkan": "Vulkan0"}[backend]
		args = append(args, "--device", device)
	}
	p, err := launch(filepath.Join(root, "engine", backend, "llama-server.exe"), args)
	if err != nil {
		return nil, zero, err
	}
	if err = ready(ctx, p, cfg); err != nil {
		p.close()
		return nil, zero, err
	}
	return p, cfg, nil
}

// ready 等待已加载模型响应，供启动探测使用，拒绝重定向和错误模型。
func ready(ctx context.Context, p *process, cfg llm.Config) error {
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if !p.alive() {
				return errors.New("引擎提前退出，请检查驱动、模型兼容性和 32K 所需内存")
			}
			// 引擎可能在权重加载完成前就能列出模型，先确认健康状态。
			probe, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.BaseURL+"/health", nil)
			if err != nil {
				return err
			}
			health, err := client.Do(probe)
			if err != nil {
				continue
			}
			health.Body.Close()
			if health.StatusCode != http.StatusOK {
				continue
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.BaseURL+"/models", nil)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
			res, err := client.Do(req)
			if err != nil {
				continue
			}
			var result struct{ Data []struct{ ID string } }
			err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result)
			res.Body.Close()
			if err == nil && res.StatusCode == 200 && len(result.Data) > 0 && result.Data[0].ID == cfg.Model && p.alive() {
				return nil
			}
		}
	}
}
