package media

// 文件职责：验证预览的不可变素材与按账号授权的读取。使用：go test。边界：只用临时目录与内存 HTTP 请求。

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPreviewAndRange 职责：覆盖补选、原文件移动、确认、取消及视频分段响应；使用：临时素材；边界：不写真实资料库。
func TestPreviewAndRange(t *testing.T) {
	root := t.TempDir()
	out := t.TempDir()
	file := filepath.Join(root, "theme.json")
	if err := os.WriteFile(file, []byte(`{"version":1,"background":{"source":"assets/云.png"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, e := Prepare(out, RandomID(), file)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Missing) != 1 || p.Promote() == nil {
		t.Fatal("缺失素材不能确认")
	}
	var pngData bytes.Buffer
	if e = png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 16, 9))); e != nil {
		t.Fatal(e)
	}
	supplied := filepath.Join(root, "星云.png")
	if e = os.WriteFile(supplied, pngData.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if e = p.Relink("assets/云.png", supplied); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(supplied); e != nil {
		t.Fatal(e)
	}
	ref := p.Document.Assets(nil)[0]
	if _, e = os.Stat(filepath.Join(out, ref)); !os.IsNotExist(e) {
		t.Fatal("预览提前写入正式库")
	}
	if e = p.Promote(); e != nil {
		t.Fatal(e)
	}
	p.Discard()
	handler := Handler(http.NotFoundHandler(), func(session, preview, work, path string) (string, string) {
		if session == p.Session && path == ref {
			return out, ""
		}
		return "", ""
	})
	url := Prefix + p.Session + "/" + ref
	req := httptest.NewRequest("GET", url, nil)
	req.Header.Set("Range", "bytes=1-5")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != 206 || !bytes.Equal(resp.Body.Bytes(), pngData.Bytes()[1:6]) || resp.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("分段响应错误 %d", resp.Code)
	}
	for _, bad := range []string{strings.Replace(url, p.Session, RandomID(), 1), url + "/../", Prefix + p.Session + "/assets/x.png"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", bad, nil))
		if rec.Code != 404 {
			t.Error("未拒绝", bad)
		}
	}
}

// TestRejectDisguisedMedia 职责：验证扩展名不能冒充媒体；使用：异常素材回归；边界：不访问系统目录。
func TestRejectDisguisedMedia(t *testing.T) {
	root := t.TempDir()
	_ = os.Mkdir(filepath.Join(root, "assets"), 0700)
	_ = os.WriteFile(filepath.Join(root, "assets", "a.png"), []byte("<html>bad file</html>"), 0600)
	_ = os.WriteFile(filepath.Join(root, "theme.json"), []byte(`{"version":1,"background":{"source":"assets/a.png"}}`), 0600)
	if _, err := Prepare(t.TempDir(), RandomID(), filepath.Join(root, "theme.json")); err == nil {
		t.Fatal("错误地读取了非图片文件")
	}
}

// TestWebPBounds 职责：核对带有效文件头的 WebP 尺寸；使用：构造超限画布；边界：不解码实际像素。
func TestWebPBounds(t *testing.T) {
	source := filepath.Join(t.TempDir(), "huge.webp")
	// 仅创建 RIFF、VP8X 和 16384 × 16384 的画布声明。
	header := []byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\xff\x3f\x00\xff\x3f\x00")
	if err := os.WriteFile(source, header, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, _, e := Copy(t.TempDir(), f, TotalLimit); e == nil || !strings.Contains(e.Error(), "尺寸") {
		t.Fatalf("未拒绝超限画布：%v", e)
	}
}

// TestVerifyExistingCopy 职责：验证复用前复查内容；使用：等长损坏和重复导入；边界：不覆盖被修改的文件。
func TestVerifyExistingCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "origin.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ref, _, err := Copy(dir, f, TotalLimit)
	if err != nil {
		t.Fatal(err)
	}
	if second, _, e := Copy(dir, f, TotalLimit); e != nil || ref != second {
		t.Fatalf("完好副本无法复用：%v", e)
	}
	damaged := bytes.Repeat([]byte{0}, buf.Len())
	if err := os.WriteFile(filepath.Join(dir, ref), damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, e := Copy(dir, f, TotalLimit); e == nil {
		t.Fatal("损坏的同名文件被当作有效素材")
	}
	if got, e := os.ReadFile(filepath.Join(dir, ref)); e != nil || !bytes.Equal(got, damaged) {
		t.Fatal("覆盖了用户改动过的文件")
	}
}
