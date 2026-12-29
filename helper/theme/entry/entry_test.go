package entry

// 文件职责：测试独立入口创建和撤销。使用：go test。边界：不会执行生成的程序或访问用户解压目录。

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestManagedEntry 职责：验证重复生成与移除不影响用户同名文件；使用：分别测试有无构建资源的环境；边界：在临时目录中完成。
func TestManagedEntry(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, Name)
	if _, e := payload.ReadFile("payload/" + runtime.GOARCH + ".bin"); e == nil {
		for _, enabled := range []bool{true, true, false, false} {
			if err := Sync(dir, enabled); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(file); (err == nil) != enabled {
				t.Fatalf("入口状态错误 %t", enabled)
			}
		}
	}
	if err := os.WriteFile(file, []byte("私人文件"), 0600); err != nil {
		t.Fatal(err)
	}
	if Sync(dir, true) == nil {
		t.Fatal("没有报告同名冲突")
	}
	if err := Sync(dir, false); err != nil {
		t.Fatal(err)
	}
	if got, e := os.ReadFile(file); e != nil || string(got) != "私人文件" {
		t.Fatal("破坏用户同名文件")
	}
}
