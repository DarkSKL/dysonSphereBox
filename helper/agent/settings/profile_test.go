package settings

// 文件职责：验证 Agent 多厂商连接档案的编解码、克隆与地址比较。
// 使用：执行 go test ./helper/agent/settings 时由测试框架调用。
// 边界：不访问数据库或网络，仅验证内存结构转换。

import "testing"

// TestProfilesRoundTrip 验证档案映射编码后能够完整解析并保留密钥。
// 使用：覆盖多厂商配置持久化格式；边界：Clone 修改不应影响原映射。
func TestProfilesRoundTrip(t *testing.T) {
	original := Profiles{
		"openai": {BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini", APIKey: "secret"},
		"custom": {BaseURL: "https://example.com/v1", Model: "local-model"},
	}
	encoded, err := Encode(original)
	if err != nil {
		t.Fatalf("Encode returned error: %v", err)
	}
	parsed := Parse(encoded)
	if parsed["openai"].APIKey != "secret" || parsed["custom"].Model != "local-model" {
		t.Fatalf("unexpected parsed profiles: %#v", parsed)
	}
	cloned := Clone(parsed)
	cloned["openai"] = Profile{BaseURL: "changed"}
	if parsed["openai"].BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("Clone mutated original map: %#v", parsed)
	}
}

// TestParseInvalidProfilesReturnsEmpty 验证损坏配置不会阻止应用读取。
// 使用：覆盖旧配置或手工损坏 JSON；边界：非法输入回退为空映射。
func TestParseInvalidProfilesReturnsEmpty(t *testing.T) {
	if parsed := Parse("{broken"); len(parsed) != 0 {
		t.Fatalf("expected empty profiles, got %#v", parsed)
	}
	if parsed := Parse(""); len(parsed) != 0 {
		t.Fatalf("expected empty profiles, got %#v", parsed)
	}
}

// TestSameBaseURL 验证地址比较忽略大小写、空白与末尾斜杠。
// 使用：密钥复用保护判断；边界：不同主机或路径仍应判定为不同地址。
func TestSameBaseURL(t *testing.T) {
	if !SameBaseURL(" https://API.OpenAI.com/v1/ ", "https://api.openai.com/v1") {
		t.Fatal("expected base URLs to match")
	}
	if SameBaseURL("https://api.openai.com/v1", "https://api.deepseek.com/v1") {
		t.Fatal("expected different base URLs not to match")
	}
}
