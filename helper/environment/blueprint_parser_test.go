package environment

// 文件职责：验证蓝图解析、预览兼容归一化、轻量头部图标解析与批量删除层级去重逻辑。
// 使用：通过 go test ./helper/environment/... 执行回归验证。
// 边界：不修改磁盘蓝图文件，也不依赖数据库或桌面运行时。

import (
	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/sphereblueprint"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// encodeSyntheticBlueprint 构造用于单元测试的最小 BLUEPRINT 编码文本。
// 职责：按给定版本号、建筑记录前缀与附加文本生成合法 gzip+Base64 与 MD5F 校验蓝图串。
// 使用：本测试文件的解析与预览归一化用例调用。
// 边界：只构造单区域单建筑蓝图，仅用于测试覆盖格式分支。
func encodeSyntheticBlueprint(t *testing.T, binVersion int32, buildingVersion int32, content string, trailing []byte) string {
	t.Helper()

	var raw bytes.Buffer
	mustWrite := func(v any) {
		if err := binary.Write(&raw, binary.LittleEndian, v); err != nil {
			t.Fatalf("写入测试二进制失败: %v", err)
		}
	}

	// 头部：version, cursorOffset(x,y), cursorTargetArea, dragBoxSize(x,y), primaryAreaIdx
	mustWrite(binVersion)
	mustWrite(int32(0))
	mustWrite(int32(0))
	mustWrite(int32(0))
	mustWrite(int32(1))
	mustWrite(int32(1))
	mustWrite(int32(0))

	// 1 个区域
	mustWrite(uint8(1))
	mustWrite(int8(0))  // index
	mustWrite(int8(-1)) // parentIndex
	mustWrite(int16(0)) // tropicAnchor
	mustWrite(int16(4)) // areaSegments
	mustWrite(int16(0)) // anchorLocalOffsetX
	mustWrite(int16(0)) // anchorLocalOffsetY
	mustWrite(int16(1)) // width
	mustWrite(int16(1)) // height

	// 1 个建筑（非传送带、非分拣器：制造台 2303）
	mustWrite(int32(1))
	mustWrite(buildingVersion) // -101 或 -102
	mustWrite(int32(0))        // index
	mustWrite(int16(2303))     // itemId
	mustWrite(int16(65))       // modelIndex
	mustWrite(int8(0))         // areaIndex
	mustWrite(float32(0))      // localOffset.x
	mustWrite(float32(0))      // localOffset.y
	mustWrite(float32(0))      // localOffset.z
	mustWrite(float32(0))      // yaw
	mustWrite(int32(-1))       // outputObjIdx
	mustWrite(int32(-1))       // inputObjIdx
	mustWrite(int8(0))         // outputToSlot
	mustWrite(int8(0))         // inputFromSlot
	mustWrite(int8(0))         // outputFromSlot
	mustWrite(int8(0))         // inputToSlot
	mustWrite(int8(0))         // outputOffset
	mustWrite(int8(0))         // inputOffset
	mustWrite(int16(0))        // recipeId
	mustWrite(int16(0))        // filterId
	mustWrite(int16(0))        // parameterCount
	if buildingVersion <= -102 {
		utf16Len := int32(len([]rune(content)))
		mustWrite(utf16Len)
		if utf16Len > 0 {
			// C# BinaryWriter.Write(string)：7-bit 编码 UTF-8 字节长度 + UTF-8 字节
			data := []byte(content)
			n := len(data)
			for n >= 0x80 {
				raw.WriteByte(byte(n&0x7F) | 0x80)
				n >>= 7
			}
			raw.WriteByte(byte(n))
			raw.Write(data)
		}
	}
	if len(trailing) > 0 {
		raw.Write(trailing)
	}

	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(raw.Bytes()); err != nil {
		t.Fatalf("压缩测试负载失败: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("关闭测试 gzip 失败: %v", err)
	}

	payload := base64.StdEncoding.EncodeToString(gzBuf.Bytes())
	header := `BLUEPRINT:0,32,2303,2001,0,0,0,0,638000000000000000,0.10.30.23292,Test%20Title+Plus,Desc`
	prefix := header + `"` + payload
	checksum := blueprint.MD5F([]byte(prefix))
	return prefix + `"` + checksum
}

func TestParseBlueprintV1Minus101AndPreviewUpgrade(t *testing.T) {
	code := encodeSyntheticBlueprint(t, 1, -101, "", nil)
	decoded, previewCode, err := ParseBlueprintCodeForPreview("\xef\xbb\xbf  " + code + "\r\n")
	if err != nil {
		t.Fatalf("解析 binVer=1/-101 蓝图失败: %v", err)
	}
	if decoded.Binary.Version != 1 {
		t.Fatalf("期望原始版本号为 1，实际 %d", decoded.Binary.Version)
	}
	if decoded.Summary.BuildingCount != 1 {
		t.Fatalf("期望建筑数 1，实际 %d", decoded.Summary.BuildingCount)
	}
	if decoded.Meta.Title != "Test Title+Plus" {
		t.Fatalf("期望标题保留加号，实际 %q", decoded.Meta.Title)
	}

	// 预览码应自动升为 binVer=2 并补足 5 字节尾部，且 MD5F 校验有效。
	upgraded, err := ParseBlueprintCode(previewCode)
	if err != nil {
		t.Fatalf("预览兼容蓝图码无法回解: %v", err)
	}
	if upgraded.Binary.Version != 2 {
		t.Fatalf("期望预览兼容版本号升为 2，实际 %d", upgraded.Binary.Version)
	}
	if upgraded.Binary.TrailingBytes != 5 {
		t.Fatalf("期望预览兼容尾部补齐 5 字节，实际 %d", upgraded.Binary.TrailingBytes)
	}
	lastQuote := strings.LastIndexByte(previewCode, '"')
	expectedMD5 := blueprint.MD5F([]byte(previewCode[:lastQuote]))
	if previewCode[lastQuote+1:] != expectedMD5 {
		t.Fatalf("期望预览码 MD5F=%s，实际=%s", expectedMD5, previewCode[lastQuote+1:])
	}
}

func TestParseBlueprintMinus102ChineseContent(t *testing.T) {
	chineseContent := "赤道黑雾基地-蓝图备注123"
	code := encodeSyntheticBlueprint(t, 2, -102, chineseContent, []byte{0, 0, 0, 0, 0})
	decoded, previewCode, err := ParseBlueprintCodeForPreview(code)
	if err != nil {
		t.Fatalf("解析含中文备注的 -102 蓝图失败: %v", err)
	}
	if len(decoded.Binary.Buildings) != 1 || decoded.Binary.Buildings[0].Content != chineseContent {
		t.Fatalf("期望解析出中文备注 %q，实际 %+v", chineseContent, decoded.Binary.Buildings)
	}
	if previewCode != code {
		t.Fatalf("已兼容的 v2 蓝图不应无故改写预览码")
	}
}

func TestParseBlueprintIconHeader(t *testing.T) {
	factoryHeader := ParseBlueprintIconHeader("\xef\xbb\xbfBLUEPRINT:0,32,2103,2003,40001,0,0,0,638000000000000000,0.10.30,Name,Desc\"payload\"MD5")
	if factoryHeader.BlueprintKind != "factory" || factoryHeader.IconLayout != 32 {
		t.Fatalf("工厂蓝图头部解析错误: %+v", factoryHeader)
	}
	wantIcons := []int{2103, 2003, 40001, 0, 0}
	if len(factoryHeader.Icons) != 5 {
		t.Fatalf("期望 5 个图标槽，实际 %+v", factoryHeader.Icons)
	}
	for i, w := range wantIcons {
		if factoryHeader.Icons[i] != w {
			t.Fatalf("槽位 %d 期望 %d，实际 %d", i, w, factoryHeader.Icons[i])
		}
	}

	sphereHeader := ParseBlueprintIconHeader("\xef\xbb\xbfDYBP:0,638000000000000000,0.10.30,1,90\"abc\"DEF")
	if sphereHeader.BlueprintKind != "sphere" || sphereHeader.IconLayout != 0 || len(sphereHeader.Icons) != 0 {
		t.Fatalf("戴森球蓝图头部解析错误: %+v", sphereHeader)
	}
}

func TestFilterTopLevelBlueprintIDs(t *testing.T) {
	resources := []BlueprintResource{
		{ID: "folder-a", ParentID: ""},
		{ID: "folder-b", ParentID: "folder-a"},
		{ID: "file-1", ParentID: "folder-b"},
		{ID: "file-2", ParentID: ""},
	}
	got := FilterTopLevelBlueprintIDs(resources, []string{"file-1", "folder-a", "folder-b", "file-2", "file-2", "missing-id"})
	want := []string{"folder-a", "file-2", "missing-id"}
	if len(got) != len(want) {
		t.Fatalf("期望去重结果 %v，实际 %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("索引 %d 期望 %q，实际 %q", i, want[i], got[i])
		}
	}
}

func TestParseRealBlueprintCorpusIfPresent(t *testing.T) {
	corpusDir := filepath.Join("..", "..", "docs", "量化蓝图算法优化3.0", "[TTenYX]全流程蓝图包v11.9")
	if _, err := os.Stat(corpusDir); err != nil {
		t.Skip("本地未找到蓝图样本库，跳过批量回归")
	}

	var factoryCount, sphereCount int
	err := filepath.WalkDir(corpusDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".txt") {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("读取蓝图文件失败 %s: %v", path, err)
			return nil
		}
		text := string(raw)
		if IsDysonSphereBlueprintCode(text) {
			sphereCount++
			if _, err := sphereblueprint.Parse(strings.TrimSpace(strings.TrimPrefix(text, "\xef\xbb\xbf"))); err != nil {
				t.Errorf("解析真实戴森球蓝图失败 %s: %v", path, err)
			}
			return nil
		}
		factoryCount++
		_, previewCode, err := ParseBlueprintCodeForPreview(text)
		if err != nil {
			t.Errorf("解析真实蓝图失败 %s: %v", path, err)
			return nil
		}
		if _, err := ParseBlueprintCode(previewCode); err != nil {
			t.Errorf("预览码回解失败 %s: %v", path, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历样本库失败: %v", err)
	}
	t.Logf("真实样本回归通过：工厂蓝图 %d 份，戴森球蓝图 %d 份", factoryCount, sphereCount)
}
