package localmodel

// 文件职责：校验与暂存本地 AI 资源。使用：设置页安装和模型目录查询。边界：仅允许固定目录内的单文件模型及独立后端包，不执行下载内容。

import (
	resourceAPI "DysonSphereBox/apiDefinition/agent"
	"DysonSphereBox/helper/environment"
	"DysonSphereBox/helper/modDependence/fileops"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Root 定位可移植资源目录，供服务层查询，不在读取时创建。
func Root() (string, error) { return (environment.Resolver{}).LibraryRoot("ai") }

// validName 限制模型文件名，供安装和推理共用，拒绝路径、设备名和别名分隔符。
func validName(name string) bool {
	return filepath.IsLocal(name) && filepath.Base(name) == name && !strings.ContainsAny(name, "/\\:,") && len(name) <= 200 && strings.TrimSpace(name) == name && strings.EqualFold(filepath.Ext(name), ".gguf")
}

// CheckModel 检查模型文件头，供加载和安装时使用，架构及量化由引擎确认。
func CheckModel(root, name string) error {
	if !validName(name) {
		return errors.New("请指定有效的 .gguf 文件名")
	}
	f, err := os.Open(filepath.Join(root, "models", name))
	if err != nil {
		return err
	}
	defer f.Close()
	var header [24]byte
	if _, err = io.ReadFull(f, header[:]); err != nil || string(header[:4]) != "GGUF" {
		return errors.New("GGUF 文件头无效或文件不完整")
	}
	return nil
}

// Models 枚举模型目录，供主控切换使用，忽略未安装完成的文件。
func Models(root string) []string {
	result := []string{}
	entries, _ := os.ReadDir(filepath.Join(root, "models"))
	for _, e := range entries {
		if e.Type().IsRegular() && validName(e.Name()) {
			result = append(result, e.Name())
		}
	}
	return result
}

// installedBackend 检查指定后端入口，供安装与运行使用，不启动程序。
func installedBackend(root, backend string) bool {
	info, err := os.Lstat(filepath.Join(root, "engine", backend, "llama-server.exe"))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// Installed 检查偏好下是否有兼容的已安装引擎，自动模式允许使用已有后端。
func Installed(root, preference string) bool {
	for _, backend := range BackendOrder(preference) {
		if installedBackend(root, backend) {
			return true
		}
	}
	return false
}

// packageBackend 识别单后端平铺 ZIP，供导入校验，拒绝混合后端包。
func packageBackend(dir string) (string, error) {
	has := func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && info.Mode().IsRegular() && info.Size() > 0
	}
	if !has("llama-server.exe") {
		return "", errors.New("引擎 ZIP 根目录须包含 llama-server.exe")
	}
	cuda, vulkan := has("ggml-cuda.dll"), has("ggml-vulkan.dll")
	if cuda && vulkan {
		return "", errors.New("请选择单个后端引擎包")
	}
	if cuda {
		if !has("cudart64_12.dll") && !has("cudart64_13.dll") {
			return "", errors.New("CUDA 引擎包缺少 CUDA 运行库")
		}
		return "cuda", nil
	}
	if vulkan {
		return "vulkan", nil
	}
	return "cpu", nil
}

// source 打开用户选定的本地文件或 HTTPS 下载，远程必须提供发布方摘要，拒绝降级跳转。
func source(ctx context.Context, path, address, digest string) (io.ReadCloser, error) {
	if path != "" {
		return os.Open(path)
	}
	u, err := url.Parse(address)
	hash, decodeErr := hex.DecodeString(digest)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || decodeErr != nil || len(hash) != sha256.Size {
		return nil, errors.New("请提供 HTTPS 直链和发布方的 64 位 SHA-256")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	client := http.Client{Timeout: 3 * time.Hour, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 8 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("资源下载失败，请检查网络和下载地址")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("下载失败，HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}

// copyResource 流式写入临时文件并核验摘要，供大模型下载使用，取消后不提交。
func copyResource(ctx context.Context, r io.Reader, path, digest string, limit int64, progress func(int64)) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	w := io.MultiWriter(f, hash)
	buf := make([]byte, 256*1024)
	var total int64
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, readErr := r.Read(buf)
		total += int64(n)
		if total > limit {
			return errors.New("资源文件过大")
		}
		if _, err = w.Write(buf[:n]); err != nil {
			return err
		}
		progress(total)
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if digest != "" && !strings.EqualFold(digest, hex.EncodeToString(hash.Sum(nil))) {
		return errors.New("SHA-256 校验失败，未安装资源")
	}
	return f.Close()
}

// Install 管理一次独占安装，供设置页调用。先在同盘暂存并校验，替换引擎失败时恢复旧目录。
func (m *Manager) Install(root, kind, path, address, digest, name string) error {
	m.mu.Lock()
	if m.closed || m.done != nil || m.users != 0 || kind == "engine" && m.proc != nil && (path != "" || name == m.backend) {
		m.mu.Unlock()
		return errors.New("请先停止本地任务并卸载引擎")
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.done = make(chan struct{})
	m.installing = true
	if path == "" {
		m.transferID = name
	}
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		close(m.done)
		m.done = nil
		m.installing = false
		m.transferID = ""
		m.bytes.Store(0)
		m.mu.Unlock()
	}()
	limit := int64(2 << 30)
	if kind == "model" {
		if path != "" {
			name = filepath.Base(path)
		}
		if !validName(name) {
			return errors.New("请填写有效的 .gguf 文件名")
		}
		limit = 128 << 30
	} else if kind != "engine" {
		return errors.New("未知资源类型")
	}
	r, err := source(ctx, path, address, digest)
	if err != nil {
		return err
	}
	defer r.Close()
	if err = os.MkdirAll(filepath.Join(root, "models"), 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".dsbox-ai-")
	if err != nil {
		return err
	}
	defer func() {
		if stage != "" {
			os.RemoveAll(stage)
		}
	}()
	file := filepath.Join(stage, "download")
	if err = copyResource(ctx, r, file, digest, limit, m.bytes.Store); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if kind == "model" {
		if err = os.Mkdir(filepath.Join(stage, "models"), 0755); err != nil {
			return err
		}
		staged := filepath.Join(stage, "models", name)
		if err = os.Rename(file, staged); err != nil {
			return err
		}
		if err = CheckModel(stage, name); err != nil {
			return err
		}
		dest := filepath.Join(root, "models", name)
		if _, err = os.Lstat(dest); !os.IsNotExist(err) {
			return errors.New("同名模型已存在，请更换文件名")
		}
		return os.Rename(staged, dest)
	}
	next := filepath.Join(stage, "engine")
	if err = fileops.ExtractZipArchiveWithLimit(ctx, file, next, 1<<30, nil); err != nil {
		return err
	}
	// CUDA 引擎和运行库共享暂存目录，全部校验完成后一起提交。
	if path == "" && name == "cuda" {
		offset := m.bytes.Load()
		runtime := resourceAPI.LocalEngineResources[name][1]
		body, err := source(ctx, "", runtime.URL, runtime.SHA256)
		if err != nil {
			return err
		}
		defer body.Close()
		archive := filepath.Join(stage, "runtime.zip")
		if err = copyResource(ctx, body, archive, runtime.SHA256, runtime.Size, func(n int64) { m.bytes.Store(offset + n) }); err != nil {
			return err
		}
		if err = fileops.ExtractZipArchiveWithLimit(ctx, archive, next, 1<<30, nil); err != nil {
			return err
		}
	}
	backend, err := packageBackend(next)
	if err != nil {
		return err
	}
	if name != "" && name != backend {
		return errors.New("引擎包后端与下载配置不一致")
	}
	target := filepath.Join(root, "engine", backend)
	if err = os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	backup := filepath.Join(stage, "previous")
	err = os.Rename(target, backup)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	replaced := err == nil
	if err = os.Rename(next, target); err != nil && replaced {
		if restore := os.Rename(backup, target); restore != nil {
			stage = ""
			return fmt.Errorf("恢复失败，原引擎已保留在 %s：%w", backup, restore)
		}
	}
	return err
}
