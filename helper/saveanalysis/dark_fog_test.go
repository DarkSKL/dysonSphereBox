package saveanalysis

// 文件职责：验证黑雾掉落筛选与新版原版存档。
// 使用：常规测试验证筛选优先级，显式提供样本时验证整档；边界：不提交玩家存档。

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDarkFogDropFilter 职责：验证星球优先于全局；使用：验证 v22 字典读取；边界：不校验物品掉落资格。
func TestDarkFogDropFilter(t *testing.T) {
	data := binary.LittleEndian.AppendUint32(nil, 2)
	for _, item := range []uint32{1101, 1102} {
		data = binary.LittleEndian.AppendUint64(data, 104<<32|uint64(item))
		data = binary.LittleEndian.AppendUint32(data, 1102-item)
	}
	r := reader{data: data}
	r.darkFog.globalBans = map[int64]bool{1101: true}
	r.readDarkFogLocalSettings()
	s := Snapshot{darkFog: r.darkFog}
	if r.offset != int64(len(data)) ||
		!s.DarkFogDropAllowed(104, 1101) || s.DarkFogDropAllowed(105, 1101) ||
		s.DarkFogDropAllowed(104, 1102) || !s.DarkFogDropAllowed(105, 1102) {
		t.Fatal("行星覆盖未优先于原版全局筛选")
	}
}

// TestNativeV8Saves 职责：验证原版新档和迁移档的整档读取；使用：使用隔离游戏生成的 v8 存档；边界：未提供样本时跳过。
func TestNativeV8Saves(t *testing.T) {
	fixtures := []struct{ env, version string }{
		{"DSP_SAVE_V8_NEW", "0.10.35.29642"},
		{"DSP_SAVE_V8_MIGRATED", "0.10.35.29642"},
		{"DSP_SAVE_V8_29659_NEW", "0.10.35.29659"},
		{"DSP_SAVE_V8_29659_MIGRATED", "0.10.35.29659"},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.env, func(t *testing.T) {
			path := os.Getenv(fixture.env)
			if path == "" {
				t.Skip("未指定原版 v8 存档")
			}
			s, err := Read(path)
			if err != nil {
				t.Fatal(err)
			}
			world := s.World()
			if s.gameVersion != fixture.version || len(world.Planets) == 0 || len(world.Stars) == 0 {
				t.Fatalf("原版 v8 世界无效：版本=%s 星系=%d 星球=%d", s.gameVersion, len(world.Stars), len(world.Planets))
			}
			newGame := strings.HasSuffix(fixture.env, "_NEW")
			if newGame {
				if !s.DarkFogCombatEnabled() || s.PlanetThemeID(103) != 1 {
					t.Fatal("原版新档未保留战斗开关和母星主题")
				}
				if !s.DarkFogDropAllowed(103, 1101) || s.DarkFogDropAllowed(104, 1101) ||
					s.DarkFogDropAllowed(103, 1102) || !s.DarkFogDropAllowed(104, 1102) {
					t.Fatalf("原版新档未保留行星覆盖和全局黑名单：全局=%v 本地=%v", s.darkFog.globalBans, s.darkFog.localSettings)
				}
			}
			realized := 0
			for _, p := range world.Planets {
				for _, zone := range s.GroundBaseZones(p.PlanetID) {
					if zone.Realized {
						realized++
						if zone.BaseID <= 0 || zone.EnemyID <= 0 || zone.Level < 0 {
							t.Fatalf("原版地面基地区域无效：%+v", zone)
						}
					}
				}
			}
			receipt := "native-bases-migrate.tsv"
			if newGame {
				receipt = "native-bases-new.tsv"
			}
			checkNativeFogBases(t, s, filepath.Join(filepath.Dir(path), receipt), realized)
			t.Logf("版本=%s 星系=%d 星球=%d 实体基地=%d", s.gameVersion, len(world.Stars), len(world.Planets), realized)
		})
	}
}

// checkNativeFogBases 职责：对照原版运行时基地编号、位置和级别；使用：与隔离样本成对的回执；边界：缺少回执时不声称独立核对。
func checkNativeFogBases(t *testing.T, s *Snapshot, path string, expected int) {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	count := 0
	for {
		var planet, base, enemy, level int64
		var x, y, z float64
		if n, err := fmt.Fscan(f, &planet, &base, &enemy, &level, &x, &y, &z); n == 0 && errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, got := range s.GroundBaseZones(planet) {
			if got.Realized && got.BaseID == base && got.EnemyID == enemy {
				found = true
				if got.Level != level || math.Abs(got.Position.X-x) > 1e-5 ||
					math.Abs(got.Position.Y-y) > 1e-5 || math.Abs(got.Position.Z-z) > 1e-5 {
					t.Fatalf("基地字段与原版运行时不符：%+v 原版等级=%d 位置=(%g,%g,%g)", got, level, x, y, z)
				}
			}
		}
		if !found {
			t.Fatalf("原版运行时的实体基地未解码：星球=%d 基地=%d 敌方实体=%d", planet, base, enemy)
		}
		count++
	}
	if count != expected {
		t.Fatalf("原版运行时存在 %d 个符合关联条件的基地，解析了 %d 个", count, expected)
	}
	t.Logf("与原版运行时独立核对了 %d 个实体基地", count)
}
