package forum

// 文件职责：验证论坛帖子 DTO 的精华字段解码。
// 使用：执行论坛 HTTP 契约回归测试。
// 边界：使用响应样本覆盖当前协议和旧服务端缺省字段。

import (
	"encoding/json"
	"testing"
)

// TestPostFeaturedJSON 职责：核对四种帖子 DTO 的精华状态和设精时间；使用：验证公开及作者侧响应解码；边界：每个响应使用新 DTO，缺省字段使用 Go 零值。
func TestPostFeaturedJSON(t *testing.T) {
	for _, sample := range []struct {
		name       string
		body       string
		isFeatured bool
		featuredAt string
	}{
		{"featured", `{"id":42,"isFeatured":true,"featuredAt":"2026-12-01T15:20:00Z"}`, true, "2026-12-01T15:20:00Z"},
		{"ordinary", `{"id":42,"isFeatured":false}`, false, ""},
		{"legacy", `{"id":42}`, false, ""},
	} {
		t.Run(sample.name, func(t *testing.T) {
			var summary PostSummary
			var detail PostDetail
			var mySummary MyPostSummary
			var myDetail MyPostDetail

			for _, target := range []struct {
				name       string
				dto        any
				isFeatured *bool
				featuredAt *string
			}{
				{"PostSummary", &summary, &summary.IsFeatured, &summary.FeaturedAt},
				{"PostDetail", &detail, &detail.IsFeatured, &detail.FeaturedAt},
				{"MyPostSummary", &mySummary, &mySummary.IsFeatured, &mySummary.FeaturedAt},
				{"MyPostDetail", &myDetail, &myDetail.IsFeatured, &myDetail.FeaturedAt},
			} {
				t.Run(target.name, func(t *testing.T) {
					if err := json.Unmarshal([]byte(sample.body), target.dto); err != nil {
						t.Fatal(err)
					}
					if *target.isFeatured != sample.isFeatured || *target.featuredAt != sample.featuredAt {
						t.Errorf("精华字段为 (%t, %q)，期望 (%t, %q)", *target.isFeatured, *target.featuredAt, sample.isFeatured, sample.featuredAt)
					}
				})
			}
		})
	}
}
