package display

// 文件职责：为界面缩放策略函数提供表驱动单元测试，覆盖常见高分辨率与边界屏幕场景。
// 使用：通过 go test ./helper/system/display 运行，校验模式归一化、自动推荐倍率与冷启动窗口尺寸推导。
// 边界：只测试无平台依赖的纯策略逻辑，不依赖 SQLite 数据库或真实 WebView2 窗口。

import (
	"testing"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// TestNormalizeMode 职责：验证自动模式、合法预设档位、带百分号输入及非法值的归一化行为。
// 使用：go test 自动执行。
// 边界：非法或非预设档位必须返回 valid=false，不得私自向上或向下取整。
func TestNormalizeMode(t *testing.T) {
	cases := []struct {
		raw      string
		wantMode string
		wantPct  int
		wantOK   bool
	}{
		{"", "auto", 0, true},
		{"  ", "auto", 0, true},
		{"auto", "auto", 0, true},
		{"AUTO", "auto", 0, true},
		{"100", "100", 100, true},
		{"115%", "115", 115, true},
		{" 125 % ", "125", 125, true},
		{"150", "150", 150, true},
		{"175", "175", 175, true},
		{"200", "200", 200, true},
		{"90", "", 0, false},
		{"133", "", 0, false},
		{"250", "", 0, false},
		{"invalid", "", 0, false},
	}

	for _, tc := range cases {
		gotMode, gotPct, gotOK := NormalizeMode(tc.raw)
		if gotMode != tc.wantMode || gotPct != tc.wantPct || gotOK != tc.wantOK {
			t.Errorf("NormalizeMode(%q) = (%q, %d, %v), want (%q, %d, %v)",
				tc.raw, gotMode, gotPct, gotOK, tc.wantMode, tc.wantPct, tc.wantOK)
		}
	}
}

// TestRecommendPercent 职责：验证 1080p/2K/超宽屏/4K/5K/竖屏及不同系统缩放下的自动推荐倍率。
// 使用：go test 自动执行。
// 边界：系统已放大至等效 1080p 逻辑密度时不得二次放大。
func TestRecommendPercent(t *testing.T) {
	cases := []struct {
		name     string
		logicalW int
		logicalH int
		wantPct  int
	}{
		{"invalid-zero", 0, 0, 100},
		{"1080p@100%", 1920, 1080, 100},
		{"1200p@100%", 1920, 1200, 100},
		{"2560x1080-ultrawide@100%", 2560, 1080, 100},
		{"2K@125%", 2048, 1152, 100},
		{"4K@200%", 1920, 1080, 100},
		{"2K@100%", 2560, 1440, 125},
		{"2K-16:10@100%", 2560, 1600, 125},
		{"3440x1440-ultrawide@100%", 3440, 1440, 125},
		{"4K@150%", 2560, 1440, 125},
		{"2K-portrait@100%", 1440, 2560, 125},
		{"4K@125%", 3072, 1728, 150},
		{"4K@100%", 3840, 2160, 175},
		{"5K@100%", 5120, 2880, 200},
	}

	for _, tc := range cases {
		got := RecommendPercent(tc.logicalW, tc.logicalH)
		if got != tc.wantPct {
			t.Errorf("%s (%dx%d): RecommendPercent = %d, want %d", tc.name, tc.logicalW, tc.logicalH, got, tc.wantPct)
		}
	}
}

// TestPickCurrentScreen 职责：验证多屏环境下当前屏优先、主屏回退与系统缩放推算。
// 使用：go test 自动执行。
// 边界：空屏幕切片需安全回退为 OSScalePercent=100。
func TestPickCurrentScreen(t *testing.T) {
	empty := PickCurrentScreen(nil)
	if empty.OSScalePercent != 100 || empty.HighDPI {
		t.Fatalf("empty PickCurrentScreen = %+v, want OSScalePercent=100 HighDPI=false", empty)
	}

	primary := runtime.Screen{IsPrimary: true, IsCurrent: false}
	primary.PhysicalSize.Width, primary.PhysicalSize.Height = 1920, 1080
	primary.Size.Width, primary.Size.Height = 1920, 1080

	current := runtime.Screen{IsPrimary: false, IsCurrent: true}
	current.PhysicalSize.Width, current.PhysicalSize.Height = 3840, 2160
	current.Size.Width, current.Size.Height = 2560, 1440

	screens := []runtime.Screen{primary, current}

	picked := PickCurrentScreen(screens)
	if picked.PhysicalWidth != 3840 || picked.LogicalWidth != 2560 || picked.OSScalePercent != 150 || !picked.HighDPI {
		t.Fatalf("PickCurrentScreen = %+v, want 3840x2160 logical 2560x1440 os=150 highDpi=true", picked)
	}
}

// TestComputeStartupWindowSize 职责：验证高分屏冷启动窗口按缩放等比放大并受屏幕可用区域上限保护。
// 使用：go test 自动执行。
// 边界：100% 缩放不调整尺寸；小屏下不会超过 88% 宽与 86% 高安全上限。
func TestComputeStartupWindowSize(t *testing.T) {
	if w, h, changed := ComputeStartupWindowSize(1024, 768, 100, 1920, 1080); changed || w != 1024 || h != 768 {
		t.Fatalf("100%% startup window = (%d,%d,%v), want (1024,768,false)", w, h, changed)
	}

	if w, h, changed := ComputeStartupWindowSize(1024, 768, 125, 2560, 1440); !changed || w != 1280 || h != 960 {
		t.Fatalf("2K@125%% startup window = (%d,%d,%v), want (1280,960,true)", w, h, changed)
	}

	if w, h, changed := ComputeStartupWindowSize(1024, 768, 175, 3840, 2160); !changed || w != 1792 || h != 1344 {
		t.Fatalf("4K@175%% startup window = (%d,%d,%v), want (1792,1344,true)", w, h, changed)
	}

	// 1080p 屏幕手动 200% 时，受 88% 宽 / 86% 高限制避免遮挡任务栏。
	w, h, changed := ComputeStartupWindowSize(1024, 768, 200, 1920, 1080)
	if !changed || w > 1689 || h > 928 {
		t.Fatalf("1080p@200%% clamped window = (%d,%d,%v), want <= (1689,928)", w, h, changed)
	}
}
