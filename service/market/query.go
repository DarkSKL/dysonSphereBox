package market

// 文件职责：校验市场查询并选择公开或个性化端点。
// 使用：资源页、模组页和桌面分享唤起。
// 边界：不对失败的登录请求降级，也不把令牌返回给 WebView。

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/market"
	h "DysonSphereBox/helper/market"
	"DysonSphereBox/helper/system/account"
	"DysonSphereBox/helper/system/deeplink"
)

// ListImportRecords 职责：同步当前服务器的本机导入状态；使用：市场列表和详情；边界：只读取本机文件，不接受前端地址或路径。
func (s *MarketService) ListImportRecords() ([]h.LocalImportRecord, error) {
	server := account.CurrentServerBaseURL()
	if server == "" {
		return []h.LocalImportRecord{}, nil
	}
	records, err := h.SyncImportRecords(server)
	if server != account.CurrentServerBaseURL() {
		return []h.LocalImportRecord{}, nil
	}
	return records, err
}

// Categories 职责：查询分类字典；使用：资源市场和模组页；边界：空会话仅访问公开接口。
func (s *MarketService) Categories(scope string) (api.Dictionary, error) {
	in := h.Input("", 0)
	if scope != "" && scope != "mod" && scope != "resource" {
		return api.Dictionary{}, h.Failure("invalid", "分类范围无效")
	}
	if scope != "" {
		in.Query = url.Values{"scope": {scope}}
	}
	return h.Do[api.Dictionary](s.ctx(), api.CategoriesAPI, in)
}

// Limits 职责：获取体积、后缀与配额约束；使用：资源市场和模组页；边界：空会话仅访问公开接口。
func (s *MarketService) Limits(key string) (api.LimitsDTO, error) {
	in := h.Input(key, 0)

	return h.Do[api.LimitsDTO](s.ctx(), api.LimitsAPI.For(key), in)
}

// MarketHome 职责：聚合资源分页与可选元数据；使用：游客或登录后的市场；边界：账号切换按服务端作用域处理。
func (s *MarketService) MarketHome(key string, q api.ResourceQuery, includeMeta, force, snapshotOnly bool) (api.Home, error) {
	in, err := h.ResourceListInput(key, q)
	if err != nil {
		return api.Home{}, err
	}
	in.Query.Set("includeMeta", strconv.FormatBool(includeMeta))
	in.Force, in.SnapshotOnly = force, snapshotOnly
	return h.Do[api.Home](s.ctx(), api.HomeAPI.For(key), in)
}

// GetResourceDetail 职责：读取资源详情和本人审核状态；使用：资源市场和模组页；边界：空会话仅访问公开接口。
func (s *MarketService) GetResourceDetail(key string, id uint) (api.ResourceDetailDTO, error) {
	return s.getResourceDetail(key, id, false)
}

// RefreshResourceDetail 职责：强制穿透本机视图缓存读取最新资源详情与审核状态；使用：创作台提交后的审核结果轮询与即时状态刷新；边界：空会话仅访问公开接口。
func (s *MarketService) RefreshResourceDetail(key string, id uint) (api.ResourceDetailDTO, error) {
	return s.getResourceDetail(key, id, true)
}

// getResourceDetail 职责：统一执行资源详情读取并补齐空切片字段；使用：GetResourceDetail 与 RefreshResourceDetail 内部复用；边界：id 为 0 时直接返回参数错误。
func (s *MarketService) getResourceDetail(key string, id uint, force bool) (api.ResourceDetailDTO, error) {
	if id == 0 {
		return api.ResourceDetailDTO{}, h.Failure("invalid", "资源编号无效")
	}
	in := h.Input(key, id)
	in.Force = force

	result, err := h.Do[api.ResourceDetailDTO](s.ctx(), api.DetailAPI.For(key), in)
	if result.Versions == nil {
		result.Versions = []api.ResourceVersionDTO{}
	}
	if result.DescriptionImages == nil {
		result.DescriptionImages = []api.MediaDTO{}
	}
	if result.MyReview != nil && result.MyReview.Images == nil {
		result.MyReview.Images = []api.MediaDTO{}
	}
	return result, err
}

// GetBlueprintPreview 职责：按当前详情版本读取单份蓝图或球壳编码；使用：市场预览与复制；边界：游客仍走公开接口，合集由预览端点拒绝。
func (s *MarketService) GetBlueprintPreview(key string, id uint) (api.BlueprintPreview, error) {
	r, err := s.GetResourceDetail(key, id)
	if err != nil {
		return api.BlueprintPreview{}, err
	}
	if r.ID != id || (r.State != "" && r.State != "visible") || (r.ResourceType != "blueprint" && r.ResourceType != "shell") {
		return api.BlueprintPreview{}, h.Failure("invalid", "资源不可预览")
	}
	return h.ReadResourcePreview(s.ctx(), key, r)
}

// ListReviews 职责：分页读取评价；使用：资源市场和模组页；边界：空会话仅访问公开接口。
func (s *MarketService) ListReviews(key string, id uint, page, size int, sort string) (api.ReviewPage, error) {
	if id == 0 {
		return api.ReviewPage{}, h.Failure("invalid", "资源编号无效")
	}
	in := h.Input(key, id)
	if !slices.Contains([]string{"", "latest", "ratingDesc", "ratingAsc"}, sort) {
		return api.ReviewPage{}, h.Failure("invalid", "评价排序无效")
	}
	in.Query = h.Pages(page, size, 50)
	if sort != "" {
		in.Query.Set("sort", sort)
	}
	result, err := h.Do[api.ReviewPage](s.ctx(), api.ReviewsAPI.For(key), in)
	for i := range result.List {
		if result.List[i].Images == nil {
			result.List[i].Images = []api.MediaDTO{}
		}
	}
	return result, err
}

// ResolveShareCode 职责：解析市场分享目标；使用：资源市场和模组页；边界：空会话仅访问公开接口。
func (s *MarketService) ResolveShareCode(key, code string) (api.ShareTarget, error) {
	in := h.Input(key, 0)
	if !deeplink.ValidShareCode(code) {
		return api.ShareTarget{}, h.Failure("invalid", "分享码应为八位字母或数字")
	}
	in.PathParams = api.Path{Code: code}
	return h.Do[api.ShareTarget](s.ctx(), api.ResolveAPI.For(key), in)
}

// GetModMarketMeta 职责：读取跨版本模组点赞与投票统计；使用：资源市场和模组页；边界：空会话仅访问公开接口。
func (s *MarketService) GetModMarketMeta(key string) (api.ModMarketMeta, error) {
	in := h.Input(key, 0)

	return h.Do[api.ModMarketMeta](s.ctx(), api.ModMetaAPI.For(key), in)
}

// MyResources 职责：按状态和关键词分页查询本人发布；使用：个人主页和资源市场；边界：要求本人会话，关键词最多 80 字符。
func (s *MarketService) MyResources(key string, page, size int, state, keyword string) (api.ResourcePage, error) {
	if !slices.Contains([]string{"", "pending", "manual", "visible", "rejected", "withdrawn", "takenDown"}, state) {
		return api.ResourcePage{}, h.Failure("invalid", "资源状态无效")
	}
	keyword = strings.TrimSpace(keyword)
	if utf8.RuneCountInString(keyword) > 80 {
		return api.ResourcePage{}, h.Failure("invalid", "关键词过长")
	}
	in := h.Input(key, 0)
	in.Query = h.Pages(page, size, 100)
	if state != "" {
		in.Query.Set("state", state)
	}
	if keyword != "" {
		in.Query.Set("keyword", keyword)
	}
	return h.Do[api.ResourcePage](s.ctx(), api.MineAPI, in)
}

// MyOverview 职责：查看本人配额与发布统计；使用：资源市场和模组页；边界：必须验证本人会话。
func (s *MarketService) MyOverview(key string) (api.Overview, error) {
	in := h.Input(key, 0)

	return h.Do[api.Overview](s.ctx(), api.OverviewAPI, in)
}

// GetCoverURL 职责：获取版本化封面；使用：资源市场和模组页；边界：只返回本地数据地址。
func (s *MarketService) GetCoverURL(key string, id uint, version string) (string, error) {
	if id == 0 || len(version) > 128 {
		return "", h.Failure("invalid", "封面信息无效")
	}
	return h.CoverURL(s.ctx(), key, id, version)
}
