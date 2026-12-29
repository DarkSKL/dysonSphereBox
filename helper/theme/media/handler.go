package media

// 文件职责：为已授权的本机作品提供支持 Range 的媒体流。使用：Wails AssetServer 中间件。边界：不接受磁盘路径或任意格式，换号后旧地址不可用。

import (
	"encoding/hex"
	"net/http"
	"path"
	"strings"
)

// Prefix 职责：本机主题资源路由前缀；使用：共用渲染器；边界：与论坛等媒体路由分开。
const Prefix = "/_dsbox-theme/"

// Handler 职责：查询会话和预览归属后返回媒体；使用：两个窗口共用；边界：拒绝过期预览、目录穿越和非只读方法。
func Handler(next http.Handler, resolve func(session, preview, work, ref string) (dir, fallback string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, Prefix) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, Prefix), "/")
		if len(parts) != 3 || len(parts[0]) != 32 || parts[1] != "assets" || !assetName.MatchString(parts[2]) {
			http.NotFound(w, r)
			return
		}
		if _, err := hex.DecodeString(parts[0]); err != nil {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		ref := "assets/" + parts[2]
		dir, fallback := resolve(parts[0], query.Get("preview"), query.Get("work"), ref)
		if dir == "" {
			http.NotFound(w, r)
			return
		}
		file, err := OpenLocal(dir, ref)
		// 快捷更换背景和历史恢复只允许回读这次预览包含的原有素材。
		if err != nil && fallback != "" {
			file, err = OpenLocal(fallback, ref)
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", Types[path.Ext(parts[2])])
		http.ServeContent(w, r, parts[2], info.ModTime(), file)
	})
}
