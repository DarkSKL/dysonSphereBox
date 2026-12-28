package audit

// 文件职责：验证审计日志文本脱敏规则。
// 使用：go test ./helper/agent/audit；边界：只测试纯函数，不写入真实日志或读取数据库。

import (
	"strings"
	"testing"
)

// TestRedactedText 验证常见凭据字段、Bearer 令牌与密钥前缀会被替换且普通文本保持不变。
func TestRedactedText(t *testing.T) {
	input := `{"apiKey":"sk-secret-12345678","token":"abc.def.ghi","password":"p@ssw0rd","note":"普通文本"} Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig`
	output := redactedText(input)
	for _, leaked := range []string{"sk-secret-12345678", "abc.def.ghi", "p@ssw0rd", "eyJhbGciOiJIUzI1NiJ9"} {
		if strings.Contains(output, leaked) {
			t.Fatalf("sensitive value %q leaked in %q", leaked, output)
		}
	}
	if !strings.Contains(output, "普通文本") {
		t.Fatalf("non-sensitive text should remain: %q", output)
	}
	if !strings.Contains(output, "[REDACTED]") {
		t.Fatalf("redaction marker missing: %q", output)
	}
}
