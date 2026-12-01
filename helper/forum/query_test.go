package forum_test

// 文件职责：验证公开帖子精华筛选的 HTTP 查询与视图缓存行为。
// 使用：执行 QueryPosts 回归测试。
// 边界：服务端使用回环 HTTP 测试桩，账号配置使用独立的内存数据库。

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	api "DysonSphereBox/apiDefinition/forum"
	systemAPI "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/forum"
	"DysonSphereBox/helper/system/account"
	systemModel "DysonSphereBox/model/system"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// TestQueryPostsOnlyFeatured 职责：验证精华筛选查询项与缓存隔离；使用：覆盖默认查询、开启筛选和切回默认；边界：串行执行并清理测试账号会话。
// 逻辑流：1. 通过回环服务复验测试身份 => 2. 交替读取默认列表和精华列表 => 3. 核对实际查询参数及各自缓存结果。
func TestQueryPostsOnlyFeatured(t *testing.T) {
	var listCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+systemAPI.APIURLGetUserInfo, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"msg":"OK","data":{"userInfo":{"ID":1}}}`)
	})
	mux.HandleFunc("GET "+api.PathPosts, func(w http.ResponseWriter, r *http.Request) {
		call := listCalls.Add(1)
		want := "page=1&pageSize=20"
		if call == 2 {
			want = "onlyFeatured=true&page=1&pageSize=20"
		}
		if r.URL.RawQuery != want {
			t.Errorf("第 %d 次列表请求的查询参数为 %q，期望 %q", call, r.URL.RawQuery, want)
		}

		w.Header().Set("Cache-Control", "no-store")
		featured := r.URL.Query().Get("onlyFeatured") == "true"
		_, _ = fmt.Fprintf(w, `{"code":0,"msg":"OK","data":{"list":[{"id":%d,"isFeatured":%t}]}}`, call, featured)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&systemModel.Config{}); err != nil {
		t.Fatal(err)
	}
	client, err := core.NewServerClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	previous := core.GLOBAL
	core.GLOBAL = &core.Global{DB: db, Configure: core.InitConfigure(), ServerClient: client}
	t.Cleanup(func() {
		if err := account.ClearSession(); err != nil {
			t.Error(err)
		}
		core.GLOBAL = previous
	})
	if err := account.SaveToken("forum-query-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := account.CurrentUser(t.Context()); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name       string
		input      api.PostListRequest
		expectedID uint
	}{
		{"default", api.PostListRequest{}, 1},
		{"onlyFeatured", api.PostListRequest{OnlyFeatured: true}, 2},
		{"cachedDefault", api.PostListRequest{Page: 1, PageSize: 20}, 1},
		{"cachedFeatured", api.PostListRequest{Page: 1, PageSize: 20, OnlyFeatured: true}, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			page, err := forum.QueryPosts(t.Context(), test.input)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.List) != 1 || page.List[0].ID != test.expectedID || page.List[0].IsFeatured != test.input.OnlyFeatured {
				t.Errorf("列表为 %+v，期望单帖 ID=%d、IsFeatured=%t", page.List, test.expectedID, test.input.OnlyFeatured)
			}
		})
	}
	if calls := listCalls.Load(); calls != 2 {
		t.Errorf("实际列表请求 %d 次，期望 2 次", calls)
	}
}
