package entry

// 文件职责：按权益管理解压目录中的独立启动入口。使用：主题服务随身份变化检查。边界：不创建桌面快捷方式，不覆盖同名的用户文件或持久化账号。

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Name 职责：指定受管理的唯一文件名；使用：创建与撤回；边界：不接收外部路径。
const Name = "主题设计器.exe"

// Flag 职责：请求独立 Wails 进程；使用：盒内启动与轻量入口；边界：只选择窗口，无授权意义。
const Flag = "--theme-designer"

// payload 职责：嵌入构建期生成的启动器；使用：匹配架构后安装；边界：缺少资源时不生成空 EXE。
//
//go:embed payload
var payload embed.FS

// lifecycle 职责：序列化入口文件更新；使用：本进程登录、退出和重试；边界：不持有账号锁。
var lifecycle sync.Mutex

// executableDigest 职责：检查小型启动器的实际内容；使用：操作已存在文件之前；边界：不跟随链接、不读取超大文件。
func executableDigest(target string) (string, error) {
	info, err := os.Lstat(target)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return "", errors.New("同名文件不属于盒子")
	}
	file, err := os.Open(target)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, io.LimitReader(file, 16<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Sync 职责：比较受管记录，同步当前架构启动器；使用：主进程确认档位时；边界：不因单纯离线调用撤回。
// 逻辑流：1. 核对当前文件及受管摘要 => 2. 必要时写入临时文件 => 3. 仅替换已确认归属的程序。
func Sync(dir string, enabled bool) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	dest := filepath.Join(dir, Name)
	marker := filepath.Join(dir, "appData", "themes", "entry.sha256")
	original, err := executableDigest(dest)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if original != "" {
		mark, readErr := os.ReadFile(marker)
		if readErr != nil || strings.TrimSpace(string(mark)) != original {
			if !enabled {
				return nil
			}
			return errors.New("解压目录有同名的个人文件，已保留。请从盒子打开设计器")
		}
	}
	if !enabled {
		if original != "" {
			if err = os.Remove(dest); err != nil && !os.IsNotExist(err) {
				return err
			}
			_ = os.Remove(marker)
		}
		return nil
	}
	data, err := payload.ReadFile("payload/" + runtime.GOARCH + ".bin")
	if err != nil {
		return fmt.Errorf("当前开发构建缺少独立入口，可在盒内启动设计器")
	}
	current := fmt.Sprintf("%x", sha256.Sum256(data))
	if original == current {
		return nil
	}
	if err = os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dsbox-designer-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if original == "" {
		if _, e := os.Lstat(dest); !os.IsNotExist(e) {
			return errors.New("设计器同名文件已存在")
		}
	} else if now, e := executableDigest(dest); e != nil || now != original {
		return errors.New("设计器文件已变化，已取消替换")
	}
	if err = os.Rename(tmp.Name(), dest); err != nil {
		return err
	}
	if err = os.WriteFile(marker, []byte(current), 0600); err != nil {
		if now, e := executableDigest(dest); e == nil && now == current {
			_ = os.Remove(dest)
		}
		return err
	}
	return nil
}

// Launch 职责：从盒子启动相同版本的独立设计宿主；使用：在线校验后；边界：子进程仍会自行重验，不传递认证信息。
func Launch(work string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, Flag, work)
	cmd.Dir = filepath.Dir(exe)
	if err = cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
