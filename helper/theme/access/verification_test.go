package access

// 文件职责：固定服务端赞助结果到本机主题能力的映射。使用：go test ./helper/theme/access。边界：使用内存中的响应对象，不访问真实账号。

import (
	"testing"

	api "DysonSphereBox/apiDefinition/sponsor"
)

// TestLevel 职责：覆盖继承、失效及返回主体异常；使用：服务端字段或档位调整后复测；边界：金额、展示名称与宣传编码均不能替代实际生效档位。
func TestLevel(t *testing.T) {
	cases := []struct {
		name    string
		status  string
		active  bool
		level   int64
		subject string
		want    int64
	}{
		{"第一档文件", "unlocked", true, 1, "17", 1},
		{"第二档设计器", "unlocked", true, 2, "17", 2},
		{"更高档位继承", "unlocked", true, 3, "17", 3},
		{"新增档位继承", "unlocked", true, 7, "17", 7},
		{"已绑定未生效", "bound_pending", true, 2, "17", 0},
		{"未绑定", "unbound", false, 0, "17", 0},
		{"活动已失效", "unlocked", false, 3, "17", 0},
		{"无有效级别", "unlocked", true, 0, "17", 0},
		{"响应属于旧登录", "unlocked", true, 3, "18", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := api.VerificationResult{UserID: 17, Membership: api.Membership{
				State: tc.status, IsActive: tc.active, Level: tc.level, LevelCode: "tier_3", AccumulatedCents: 88800,
			}}
			if level := Level(result, tc.subject); level != tc.want {
				t.Fatalf("档位 = %d，预期 %d", level, tc.want)
			}
		})
	}
}
