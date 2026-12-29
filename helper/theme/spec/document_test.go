package spec

// 文件职责：覆盖两个制作入口共用的规范。使用：go test。边界：不读取真实作品。

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestHandbookExamples 职责：按真实导入规范解析开放手册；使用：示例或格式变更；边界：不要求存在示例图片或联网。
func TestHandbookExamples(t *testing.T) {
	guide, err := os.ReadFile("../../../guide/themes/主题编写手册.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := regexp.MustCompile("(?s)```json\\s+(.*?)```").FindAllSubmatch(guide, -1)
	if len(examples) < 6 {
		t.Fatal("入门、透明首页、背景、顶部栏、模组导航与双图鉴示例不完整")
	}
	for i, example := range examples {
		if _, err = Parse(string(example[1])); err != nil {
			t.Errorf("手册示例 %d 解析失败 %v", i+1, err)
		}
	}
}

// TestTitleBar 职责：保护主题切换入口；使用：文件导入、设计器和本地库共用解析；边界：老作品自动沿用默认顶部栏。
func TestTitleBar(t *testing.T) {
	for _, doc := range []string{
		`{"version":1}`,
		`{"version":1,"titleBar":{"items":[{"type":"themes"}]}}`,
		`{"version":1,"titleBar":{"height":40,"gap":20,"windowSide":"left","color":"#fff","backgroundColor":"#123456","backgroundOpacity":0,"divider":false,"items":[{"type":"brand","text":"星海"},{"type":"pageTitle","align":"center"},{"type":"themes","hidden":false,"display":"both","size":26,"align":"left"},{"type":"toggleMode","hidden":true}]}}`,
	} {
		if _, err := Parse(doc); err != nil {
			t.Errorf("有效的顶部栏被拒绝 %v", err)
		}
	}
	for _, bar := range []string{
		`null`, `{}`, `{"items":[]}`, `{"items":[{"type":"themes","hidden":true}]}`,
		`{"items":[{"type":"brand","text":"我的主题"}]}`,
		`{"items":[{"type":"themes"},{"type":"themes","hidden":true}]}`,
		`{"items":[{"type":"themes"},{"type":"settings"},{"type":"settings"}]}`,
	} {
		doc := `{"version":1,"titleBar":` + bar + `,"navigation":{"items":[{"id":"link","title":"我的主题","action":"themes"}]}}`
		if _, err := Parse(doc); err == nil || !strings.Contains(err.Error(), "顶部栏") {
			t.Errorf("未拦截或没有明确提示 %s，结果 %v", bar, err)
		}
	}
	for _, bar := range []string{
		`{"items":[{"type":"themes","size":0}]}`, `{"items":[{"type":"themes","color":"#00000000"}]}`,
		`{"items":[{"type":"themes","text":"关闭"}]}`, `{"items":[{"type":"themes","action":"account"}]}`,
		`{"items":[{"type":"themes","hidden":"false"}]}`, `{"items":[{"type":"themes","align":"outside"}]}`,
		`{"items":[{"type":"themes","opacity":0}]}`, `{"items":[{"type":"themes"}],"height":0}`,
		`{"items":[{"type":"themes"}],"backgroundOpacity":-1}`, `{"items":[{"type":"themes"}],"windowSide":"hidden"}`,
	} {
		if _, err := Parse(`{"version":1,"titleBar":` + bar + `}`); err == nil {
			t.Errorf("无效的属性没有拦截 %s", bar)
		}
	}
}

// TestHomeBackground 职责：背景与首页文字分开校验；使用：新旧主题共用；边界：场景字段不可借用到其他模块。
func TestHomeBackground(t *testing.T) {
	for _, node := range []string{
		`{"type":"game.home.results","props":{"sceneOpacity":0,"hideBrand":true,"hideProgress":false,"text":"欢迎回来"}}`,
		`{"type":"game.home.results","style":{"backgroundOpacity":1}}`,
		`{"type":"game.home.results","style":{"backgroundOpacity":0}}`,
		`{"type":"game.home.results","props":{"textPosition":"bottom-right","titleSize":42}}`,
		`{"type":"game.home.results"}`,
	} {
		if _, err := Parse(`{"version":1,"pages":[{"id":"p","title":"首页","children":[{"id":"hello",` + node[1:] + `]}]}`); err != nil {
			t.Error(err)
		}
	}
	for _, node := range []string{
		`{"type":"game.mods.results","props":{"sceneOpacity":0.2}}`,
		`{"type":"button","props":{"hideBrand":true}}`,
		`{"type":"game.home.results","props":{"hideProgress":"no"}}`,
		`{"type":"game.home.results","props":{"sceneOpacity":1.1}}`,
		`{"type":"game.home.results","props":{"textPosition":"elsewhere"}}`,
		`{"type":"game.home.results","props":{"titleSize":73}}`,
		`{"type":"game.settings.results","props":{"titleSize":42}}`,
		`{"type":"game.home.results","style":{"backgroundOpacity":-0.1}}`,
	} {
		if _, err := Parse(`{"version":1,"pages":[{"id":"p","title":"首页","children":[{"id":"hello",` + node[1:] + `]}]}`); err == nil {
			t.Errorf("错误配置通过校验 %s", node)
		}
	}
}

// TestDesignerDocuments 职责：核对设计器生成的文件与导入的同构性；使用：npm run test:themes 传入临时样例集；边界：只读取测试数据。
func TestDesignerDocuments(t *testing.T) {
	path := os.Getenv("DSBOX_THEME_TEST_DOCUMENTS")
	if path == "" {
		t.Skip("从 frontend 执行 npm run test:themes 可同时验证设计器生成的文件")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]json.RawMessage
	if err = json.Unmarshal(raw, &examples); err != nil || len(examples) == 0 {
		t.Fatalf("缺少设计器样例 %v", err)
	}
	for name, example := range examples {
		doc, err := Parse(string(example))
		if err != nil {
			t.Errorf("设计器 %s 生成了无效配置 %v", name, err)
			continue
		}
		if parsed, err := Parse(doc.JSON()); err != nil || parsed.JSON() != doc.JSON() {
			t.Errorf("设计器 %s 的配置读取后发生变化 %v", name, err)
		}
	}
}

// TestListContract 职责：逐项覆盖内置条目模板；使用：目录或规范变更后的回归；边界：不加载真实业务数据。
func TestListContract(t *testing.T) {
	for kind, keys := range itemCatalog() {
		template := map[string]any{}
		parts := map[string]any{}
		for key, enabled := range keys {
			if key == "$grid" {
				if enabled {
					template["gap"], template["minWidth"] = 12, 180
				}
				continue
			}
			parts[key] = map[string]any{"x": -10, "y": 6, "rotation": 32, "style": map[string]string{"color": "#B1E8FF"}}
		}
		template["parts"] = parts
		data, _ := json.Marshal(template)
		raw := `{"version":1,"navigation":{"children":[{"id":"a","type":"` + kind + `","items":` + string(data) + `}]}}`
		if _, err := Parse(raw); err != nil {
			t.Errorf("%s 无法解析 %v", kind, err)
		}
	}
	for _, layer := range []string{
		`"type":"encyclopedia.search","items":{}`,
		`"type":"text","items":{"parts":{"title":{}}}`,
		`"type":"encyclopedia.results","items":{"parts":{"author":{}}}`,
		`"type":"system.log.results","items":{"minWidth":120}`,
		`"type":"game.mods.results","items":{"parts":{"title":{"selector":"body"}}}`,
		`"type":"game.mods.results","items":{"parts":{"action":{"action":"headless"}}}`,
		`"type":"game.mods.results","items":{"parts":{"title":{"style":{"color":"red!important"}}}}`,
	} {
		if _, err := Parse(`{"version":1,"navigation":{"children":[{"id":"a",` + layer + `}]}}`); err == nil {
			t.Errorf("接受了越界条目 %s", layer)
		}
	}
}

// TestDocumentContract 职责：验证双图鉴、嵌套和素材重写；使用：回归；边界：不执行预览动作。
func TestDocumentContract(t *testing.T) {
	text := `{"version":1,"name":"星空对照","home":"home","background":{"source":"assets/星空.mp4","fit":"cover"},"navigation":{"dock":"bottom","height":60,"items":[{"id":"nav","title":"对照","page":"home"},{"id":"mods","title":"模组","route":"game.mods"}]},"instances":{"left":"encyclopedia","right":"encyclopedia"},"pages":[{"id":"home","title":"对照","layout":{"type":"grid","columns":2,"gap":16},"children":[{"id":"a","type":"column","children":[{"id":"q1","type":"encyclopedia.search","instance":"left"},{"id":"r1","type":"encyclopedia.results","instance":"left"}]},{"id":"b","type":"column","children":[{"id":"q2","type":"encyclopedia.search","instance":"right"},{"id":"r2","type":"encyclopedia.results","instance":"right"}]}]}]}`
	doc, err := Parse("\ufeff" + text)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Assets(map[string]string{"assets/星空.mp4": "assets/新.mp4"}); len(got) != 1 || !strings.Contains(doc.JSON(), "新.mp4") {
		t.Fatalf("素材未按引用替换 %v", got)
	}
	if _, err = Parse(doc.JSON()); err != nil {
		t.Fatal(err)
	}
	if _, err = Parse(strings.Replace(text, `"instance":"right"`, `"instance":"left"`, 1)); err == nil {
		t.Fatal("接受了两份搜索框共用同一实例")
	}
}

// TestInvalidDocuments 职责：验证结构错误和动作边界；使用：拒绝危险或不完整配置；边界：无网络和文件系统依赖。
func TestInvalidDocuments(t *testing.T) {
	for _, bad := range []string{
		`{"version":1,"navigation":{"items":[{"id":"broken","title":"活动","route":"game.home","slug":"test"}]}}`,
		`{"version":1,"navigation":{"items":[{"id":"broken","title":"活动","route":"community.activity","slug":"../game"}]}}`,
		`{"version":1,"instances":{"a":"community.activity"},"pages":[{"id":"c","title":"活动","children":[{"id":"a","type":"community.activity.tools","instance":"a","props":{"slug":"first"}},{"id":"b","type":"community.activity.results","instance":"a","props":{"slug":"second"}}]}]}`,
		`{"version":1,"background":{"source":"assets/a.mp4","poster":"assets/b.MP4"}}`,
		`{"version":1,"navigation":{"children":[{"type":"image","id":"a","props":{"source":"assets/loop.mp4"}}]}}`,
		`{"version":1,"background":{"source":"assets/code.html"}}`,
	} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("接受了错误字段或媒体类型 %s", bad)
		}
	}
	doc, err := Parse(`{"version":1,"instances":{"source":"encyclopedia","poster":"encyclopedia"},"background":{"source":"assets/a.Mp4","poster":"assets/封面.PNG"}}`)
	if err != nil || len(doc.Assets(nil)) != 2 || doc.CheckFormats(map[string]string{"assets/封面.PNG": "x.mp4"}) == nil {
		t.Fatalf("错误处理实例名或补选类型：%v", err)
	}
	for _, s := range []string{`{}`, `{"version":2}`, `{"version":1,"version":1}`, `{"version":1}{}`, `{"version":1,"script":"run"}`, `{"version":1,"home":"missing"}`, `{"version":1,"style":{"color":"url(test)"}}`, `{"version":1,"navigation":{"children":[{"id":"a","type":"button","action":"exec"}]}}`, `{"version":1,"navigation":{"children":[{"id":"a","type":"x.y"}]}}`, `{"version":1,"pages":[{"id":"a","title":"A"},{"id":"a","title":"B"}]}`, `{"version":1,"instances":{"x":"wrong"}}`, `{"version":1,"pages":[{"title":"对照","id":"a","children":[{"id":"b","type":"encyclopedia.results","instance":"gone"}]}]}`} {
		if _, e := Parse(s); e == nil {
			t.Errorf("接受了无效内容 %s", s)
		}
	}
	for _, p := range []string{"../secret", "assets/../game.exe", "assets//foo.png", "file:///test", "assets/a:b", "https://example.org/a", "assets/dir/../../a"} {
		if _, e := Parse(`{"version":1,"background":{"source":"` + p + `"}}`); e == nil {
			t.Errorf("接受越界素材 %s", p)
		}
	}
}
