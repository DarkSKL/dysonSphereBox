package mod

// 文件职责：编排 Mod 安装、冲突、更新和卸载。使用：所有更改经 Mod 写入权限。边界：只调用已注入的安装服务，取消时沿用目标包键。

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"DysonSphereBox/agent/toolkit"
	contract "DysonSphereBox/helper/modDependence/installer/contract"
)

// installModArgs 职责：install_mod 参数；使用：解析并安装 Thunderstore 包；边界：version 可为空。
type installModArgs struct {
	// Namespace 职责：包命名空间；使用：解析远端包；边界：必填。
	Namespace string `json:"namespace"`
	// Name 职责：包名；使用：解析远端包；边界：必填。
	Name string `json:"name"`
	// Version 职责：目标版本；使用：解析远端包；边界：为空使用最新版。
	Version string `json:"version"`
}

// continueInstallArgs 职责：continue_install 参数；使用：处理安装冲突；边界：action 仅 overwrite/skip/fail。
type continueInstallArgs struct {
	// PackageKey 职责：安装包 key；使用：定位安装会话；边界：必填。
	PackageKey string `json:"packageKey"`
	// Action 职责：冲突动作；使用：ContinueRemotePackageInstall；边界：overwrite/skip/fail。
	Action string `json:"action"`
}

// packageKeyArgs 职责：仅含 packageKey 的参数；使用：取消与卸载工具；边界：必填。
type packageKeyArgs struct {
	// PackageKey 职责：安装包 key；使用：定位安装或已安装包；边界：必填。
	PackageKey string `json:"packageKey"`
}

// normalize 职责：校验来源包键。使用：更新、卸载与取消共用。边界：不自行推算包身份。
func (in *packageKeyArgs) normalize() (err error) {
	in.PackageKey, err = toolkit.TrimText(in.PackageKey, "packageKey", true, 0)
	return
}

// installOptions 职责：复核写入及安装依赖。使用：已知包键的工具。边界：解析远端包另需市场服务。
func (s Tools) installOptions() toolkit.AdaptOptions {
	return s.mutation(s.Installer != nil, "安装服务不可用")
}

// waitInstall 职责：等待安装或更新并转发取消。使用：保留原有异步执行语义。边界：通道只容纳一次终态，调用方放弃等待后不阻塞生产者。
func (s Tools) waitInstall(ctx context.Context, key, operation string, run func() (*contract.PackageInstallResult, error)) (*contract.PackageInstallResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type outcome struct {
		value *contract.PackageInstallResult
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		var out outcome
		defer func() {
			if recover() != nil {
				out.err = fmt.Errorf("%s过程发生异常", operation)
			}
			done <- out
		}()
		out.value, out.err = run()
	}()
	select {
	case out := <-done:
		if out.err == nil && out.value == nil {
			return nil, fmt.Errorf("未获取到%s结果", operation)
		}
		return out.value, out.err
	case <-ctx.Done():
		_ = s.Installer.CancelRemotePackageInstall(key)
		return nil, fmt.Errorf("%s已取消", operation)
	}
}

// ToolInstallMod 职责：先解析包，再交由安装服务提交。使用：按命名空间和包名定位。边界：查不到包不启动安装。
func (s Tools) ToolInstallMod() toolkit.Handler {
	opts := s.mutation(s.Marketplace != nil && s.Installer != nil, "Mod 市场或安装服务不可用")
	return toolkit.Adapt(opts, func(in *installModArgs) error {
		in.Namespace, in.Name, in.Version = strings.TrimSpace(in.Namespace), strings.TrimSpace(in.Name), strings.TrimSpace(in.Version)
		if in.Namespace == "" || in.Name == "" {
			return errors.New("namespace 与 name 不能为空")
		}
		return nil
	}, func(ctx context.Context, in installModArgs) (*contract.PackageInstallResult, error) {
		pack, err := s.Marketplace.ResolveThunderstorePackage(in.Namespace, in.Name, in.Version)
		if err != nil {
			return nil, err
		}
		if pack == nil {
			return nil, errors.New("未解析到目标 Mod 包")
		}
		return s.waitInstall(ctx, pack.Key, "安装", func() (*contract.PackageInstallResult, error) { return s.Installer.InstallRemotePackage(*pack) })
	}, func(v *contract.PackageInstallResult) any {
		return map[string]any{"packageKey": v.PackageKey, "packageName": v.PackageName, "installed": v.Installed, "skipped": v.Skipped, "message": v.Message}
	})
}

// ToolUpdateMod 职责：提取登记包对应的最新目标。使用：复用安装取消路径。边界：取消时使用目标包键而非旧包键。
func (s Tools) ToolUpdateMod() toolkit.Handler {
	return toolkit.Adapt(s.installOptions(), (*packageKeyArgs).normalize, func(ctx context.Context, in packageKeyArgs) (map[string]any, error) {
		updates, err := s.Installer.CheckInstalledPackageUpdates(false)
		if err != nil {
			return nil, err
		}
		targetKey := ""
		for _, update := range updates {
			if update.PackageKey == in.PackageKey {
				targetKey = update.LatestPackage.Key
				break
			}
		}
		if targetKey == "" {
			return nil, errors.New("未找到该 Mod 的可用更新")
		}
		res, err := s.waitInstall(ctx, targetKey, "更新", func() (*contract.PackageInstallResult, error) {
			return s.Installer.UpdateRemotePackage(in.PackageKey, targetKey)
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"packageKey": res.PackageKey, "targetPackageKey": targetKey, "packageName": res.PackageName, "installed": res.Installed, "message": res.Message}, nil
	}, nil)
}

// ToolContinueInstall 职责：按选定策略处理冲突。使用：传入原安装会话的包键。边界：不能更改安装目标。
func (s Tools) ToolContinueInstall() toolkit.Handler {
	return toolkit.Adapt(s.installOptions(), func(in *continueInstallArgs) error {
		key, err := toolkit.TrimText(in.PackageKey, "packageKey", true, 0)
		if err != nil {
			return err
		}
		in.PackageKey = key
		in.Action = strings.ToLower(strings.TrimSpace(in.Action))
		if !slices.Contains([]string{"overwrite", "skip", "fail"}, in.Action) {
			return errors.New("action 只能是 overwrite、skip 或 fail")
		}
		return nil
	}, func(_ context.Context, in continueInstallArgs) (*contract.PackageInstallResult, error) {
		return s.Installer.ContinueRemotePackageInstall(in.PackageKey, in.Action)
	}, func(v *contract.PackageInstallResult) any {
		return map[string]any{"packageKey": v.PackageKey, "installed": v.Installed, "skipped": v.Skipped, "message": v.Message}
	})
}

// ToolCancelInstall 职责：取消当前安装。使用：按原包键转发。边界：回执只说明取消请求已受理。
func (s Tools) ToolCancelInstall() toolkit.Handler {
	return toolkit.Adapt(s.installOptions(), (*packageKeyArgs).normalize, func(_ context.Context, in packageKeyArgs) (string, error) {
		return in.PackageKey, s.Installer.CancelRemotePackageInstall(in.PackageKey)
	}, func(key string) any {
		return map[string]any{"packageKey": key, "canceled": true, "message": "已请求取消安装"}
	})
}

// ToolUninstallMod 职责：卸载已登记的 Mod。使用：按包键进入业务流程。边界：文件归属由安装器判定。
func (s Tools) ToolUninstallMod() toolkit.Handler {
	return toolkit.Adapt(s.installOptions(), (*packageKeyArgs).normalize, func(_ context.Context, in packageKeyArgs) (*contract.PackageInstallResult, error) {
		return s.Installer.UninstallRemotePackage(in.PackageKey)
	}, func(v *contract.PackageInstallResult) any {
		return map[string]any{"packageKey": v.PackageKey, "uninstalled": v.Uninstalled, "message": v.Message}
	})
}
