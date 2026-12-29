package workspacecode

// 文件职责：验证传送带坡度选项通过工作区方案码、离线 JSON 与生成请求。
// 使用：从第一版真实载荷重建量化方案后，遍历四种模式和两种密度。
// 边界：这里只检查选项传递、兼容与缓存隔离，成图坡度另由几何测试验证。

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint/build"
	algorithm "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/factory"
	"DysonSphereBox/helper/factory/contract"
)

// TestVerticalBeltSettingRoundTrip 职责：从无此字段的旧分享码往返。使用：开启和关闭分别覆盖全部策略。边界：不让布局限制改变原量化计划。
func TestVerticalBeltSettingRoundTrip(t *testing.T) {
	ctx := t.Context()
	legacy, err := wrap([]byte(`{"v":1,"t":[{"i":1101,"r":"60"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	original, err := Decode(ctx, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if original.Setting.DisableVerticalBelts {
		t.Fatal("旧方案被自动限制坡度")
	}
	for mode := 1; mode <= 4; mode++ {
		for _, density := range []string{"standard", "dense"} {
			var previous string
			for _, disabled := range []bool{false, true, false} {
				setting := original.Setting
				setting.DisableVerticalBelts = disabled
				setting.LockTransportLevels = mode%2 == 0
				setting.EconomizeTransport = !setting.LockTransportLevels
				input := factorycontract.WorkspaceCodeEncodeRequest{Request: original.Request, Mode: mode, Density: density, Setting: setting}
				code, err := Encode(ctx, input)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := unwrap(code)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(raw, []byte(`"disableVerticalBelts"`)) != disabled {
					t.Fatalf("未按缺省省略坡度字段 %s", raw)
				}
				restored, err := Decode(ctx, code)
				if err != nil {
					t.Fatal(err)
				}
				got := restored.Setting
				if restored.Plan.PlanID != original.Plan.PlanID || restored.Mode != mode || restored.Density != density || got.DisableVerticalBelts != disabled || got.LockTransportLevels != setting.LockTransportLevels || got.EconomizeTransport != setting.EconomizeTransport {
					t.Fatalf("工作区往返改变方案或选项，模式 %d，密度 %s，设置 %+v", mode, density, got)
				}
				text, err := factory.MarshalWorkspace(factorycontract.WorkspaceRequest{Request: restored.Request, Plan: restored.Plan, Setting: got, Mode: mode, Density: density})
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(text, `"disableVerticalBelts"`) != disabled {
					t.Fatal("工作区文件未保留坡度选择")
				}
				var stored factorycontract.WorkspaceRequest
				if err = json.Unmarshal([]byte(text), &stored); err != nil {
					t.Fatal(err)
				}
				if stored.Setting.DisableVerticalBelts != disabled {
					t.Fatal("读取工作区丢失坡度选择")
				}
				// 工作区和生成器使用同一 Setting。规范请求必须区分开关并保持未设字段的原身份。
				request := build.Request{Plan: stored.Plan, Mode: mode, Density: density, Setting: stored.Setting}
				normalized, err := algorithm.NormalizeInputRequest(ctx, request)
				if err != nil {
					t.Fatal(err)
				}
				snapshot, err := normalized.RequestSnapshot()
				if err != nil {
					t.Fatal(err)
				}
				if snapshot.Setting.DisableVerticalBelts != disabled {
					t.Fatal("规范化或请求快照丢失坡度设置")
				}
				if disabled {
					if normalized.Fingerprint() == previous {
						t.Fatal("开启坡度限制后仍复用旧请求身份")
					}
				} else {
					if previous != "" && normalized.Fingerprint() != previous {
						t.Fatal("关闭后未恢复原请求身份")
					}
					previous = normalized.Fingerprint()
				}
			}
		}
	}
}

// TestVerticalBeltSettingRejectsInvalidType 职责：拒绝损坏的分享码。使用：检查空值和非布尔类型。边界：字段缺失留给旧码兼容测试。
func TestVerticalBeltSettingRejectsInvalidType(t *testing.T) {
	for _, value := range []string{"null", "1", `"true"`} {
		code, err := wrap([]byte(`{"v":1,"t":[{"i":1101,"r":"60"}],"s":{"disableVerticalBelts":` + value + `}}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Decode(t.Context(), code); err == nil {
			t.Fatalf("接收了非法坡度选项 %s", value)
		}
	}
}
