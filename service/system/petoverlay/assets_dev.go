//go:build dev && !bindings

package petoverlay

// 文件职责：在开发模式加载并检查本地构建的悬浮页面。
// 使用：原生窗口首次显示时读取，协调循环随后按秒检查。
// 边界：只读客户端 frontend/dist，构建期间始终保留上一份完整页面。

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// petOverlayPage 职责：缓存最近检查的文件信息和有效页面；使用：加载与轮询共用；边界：锁只保护页面缓存。
type petOverlayPage struct {
	mu sync.Mutex
	// nextCheck 首次加载前为零，避免尚未创建 WebView2 就触发重建。
	nextCheck time.Time
	// checked 包括已读完但无效的产物，避免每秒重复读取；html 只接受完整内容。
	checked os.FileInfo
	html    string
}

// loadPetOverlayHTML 职责：交付本轮实际页面；使用：原生首次创建 WebView2；边界：仅更新独立缓存，不改协调状态。
func (c *petOverlayController) loadPetOverlayHTML() (string, error) {
	page := &c.page
	page.mu.Lock()
	defer page.mu.Unlock()
	page.refresh()
	page.nextCheck = time.Now().Add(time.Second)
	if page.html == "" {
		return "", errors.New("开发模式尚未构建悬浮宠物页面")
	}
	return page.html, nil
}

// petOverlayHTMLChanged 职责：限频检查新页面；使用：协调循环；边界：首次加载前和检查间隔内不访问磁盘。
func (c *petOverlayController) petOverlayHTMLChanged(now time.Time) bool {
	page := &c.page
	page.mu.Lock()
	defer page.mu.Unlock()
	if page.nextCheck.IsZero() || now.Before(page.nextCheck) {
		return false
	}
	page.nextCheck = now.Add(time.Second)
	return page.refresh()
}

// refresh 职责：仅在内容变化时替换缓存；使用：持锁调用；边界：文件缺失、读取不稳或产物不完整时保留旧页。
// 逻辑流：用同一句柄检查文件版本并读取 => 核对宿主限制和内联脚本 => 比较实际交付的 HTML。
func (page *petOverlayPage) refresh() bool {
	root, err := os.OpenRoot(".")
	if err != nil {
		return false
	}
	defer root.Close()
	file, err := root.Open("frontend/dist/pet-overlay.html")
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > (2<<20)-1024 {
		return false
	}
	if prev := page.checked; prev != nil && prev.Size() == info.Size() &&
		prev.ModTime().Equal(info.ModTime()) && os.SameFile(prev, info) {
		return false
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(file, data); err != nil {
		return false
	}
	after, err := file.Stat()
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return false
	}
	page.checked = info
	html := string(data)
	if html == page.html || !utf8.ValidString(html) || strings.IndexByte(html, 0) >= 0 ||
		strings.Contains(html, "<!-- PET_SCRIPT -->") || strings.Contains(html, "<!-- PET_STYLE -->") ||
		!strings.HasSuffix(strings.TrimSpace(html), "</html>") {
		return false
	}
	_, inline, _ := strings.Cut(html, "<script>")
	script, tail, ok := strings.Cut(inline, "</script>")
	if !ok || strings.TrimSpace(script) == "" || !strings.Contains(tail, "</body>") {
		return false
	}
	page.html = html
	return true
}
