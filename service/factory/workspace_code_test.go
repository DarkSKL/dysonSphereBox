package factory

// 文件职责：回放页面实际使用的两个绑定及随后的生成操作；边界：内存服务不启动桌面窗口，不访问用户文件。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"DysonSphereBox/core/diagnostics"
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	contract "DysonSphereBox/helper/factory/contract"
	"DysonSphereBox/helper/quant"
)

// TestWorkspaceCodeBridge 从一个新服务导入另一实例导出的方案，确认可信快照可直接用于蓝图生成。
func TestWorkspaceCodeBridge(t *testing.T) {
	dir := t.TempDir()
	logs, err := diagnostics.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	previous := diagnostics.Default
	diagnostics.Default = logs
	t.Cleanup(func() { diagnostics.Default = previous; _ = logs.Close() })
	sender := new(Service)
	req := contract.WorkspaceCodeEncodeRequest{Mode: 1, Request: quant.Request{Targets: []quant.Target{{ItemID: 1101, RateExact: "1/3"}}}}
	encoded := sender.EncodeWorkspaceCode(req)
	if encoded.Code != "OK" || encoded.Data == nil {
		t.Fatalf("编码失败：%+v", encoded.Status)
	}
	receiver := new(Service)
	imported := receiver.DecodeWorkspaceCode(contract.WorkspaceCodeDecodeRequest{Code: encoded.Data.Code})
	if imported.Code != "OK" || imported.Data == nil {
		t.Fatalf("导入失败：%+v", imported.Status)
	}
	restored := imported.Data
	result := receiver.Generate(build.Request{Plan: restored.Plan, Mode: restored.Mode, Density: restored.Density, Setting: restored.Setting, SurfaceLayout: restored.SurfaceLayout})
	if result.Code != "OK" || result.Data == nil {
		t.Fatalf("导入后直接生成失败：%+v", result.Status)
	}
	if _, err := blueprint.Decode(result.Data.Blueprint, true); err != nil {
		t.Fatal(err)
	}
	failed := receiver.DecodeWorkspaceCode(contract.WorkspaceCodeDecodeRequest{Code: "invalid"})
	if failed.Code != "PLAN_E_FORMAT" || failed.Data != nil || len(receiver.plans) != 1 {
		t.Fatal("损坏编码改变了可信方案缓存")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("缺少独立审计日志：%v", err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(raw), "factory.workspace.encode") || !strings.Contains(string(raw), "factory.workspace.decode") || strings.Contains(string(raw), encoded.Data.Code) {
		t.Fatalf("分享操作日志缺失或包含完整编码：%v", err)
	}
}
