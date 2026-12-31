package forum

// 文件职责：声明论坛帖子详情聚合接口。
// 使用：打开帖子或刷新当前阅读视图；边界：只有显式不计浏览的读取可进入缓存。

import (
	"net/http"
	"time"

	api "DysonSphereBox/apiDefinition"
)

// PostBundle 职责：投影帖子、主楼回复与作者；使用：初次进入详情；边界：作者近期帖子最多三篇。
type PostBundle struct {
	Post              PostDetail    `json:"post"`
	Replies           ReplyPage     `json:"replies"`
	Author            AuthorProfile `json:"author"`
	AuthorRecentPosts []PostSummary `json:"authorRecentPosts"`
}

// PostBundleRequest 职责：表达详情分页及浏览意图；使用：Wails 请求；边界：仅显式打开才设置 RecordView。
type PostBundleRequest struct {
	SessionKey    string `json:"sessionKey"`
	PostID        uint   `json:"postId"`
	ReplyPage     int    `json:"replyPage"`
	ReplyPageSize int    `json:"replyPageSize"`
	RecordView    bool   `json:"recordView"`
	Force         bool   `json:"force,omitempty"`
	SnapshotOnly  bool   `json:"snapshotOnly,omitempty"`
}

// 聚合路由兼有计次和只读两种调用，后台重验只使用只读描述。
const pathPostBundle = "/client/forum/posts/{{ID}}/bundle"

var (
	PostBundleRecordAPI = forumJSON("forum.postBundleRecord", "打开帖子并计次", http.MethodGet, pathPostBundle)
	PostBundleAPI       = postDetailQuery("forum.postBundle", "查询帖子详情聚合", pathPostBundle, 20*time.Second, 3*time.Minute,
		api.CacheSource{API: UpdatePostID, MatchTarget: true}, api.CacheSource{API: DeletePostID, MatchTarget: true},
		api.CacheSource{API: WithdrawPostID, MatchTarget: true}, api.CacheSource{API: RestorePostID, MatchTarget: true},
		api.CacheSource{API: PublishReplyID, MatchTarget: true}, api.CacheSource{API: DeleteReplyID, MatchTarget: true},
		api.CacheSource{API: PostLikeID, MatchTarget: true}, api.CacheSource{API: PostFavoriteID, MatchTarget: true},
		api.CacheSource{API: PostReplyLikeID, MatchTarget: true}, api.CacheSource{API: SetPostFeaturedID, MatchTarget: true},
		api.CacheSource{API: HideTargetID}, api.CacheSource{API: WithdrawReplyByModeratorID, MatchTarget: true},
		api.CacheSource{API: EquipMyTitleID},
		api.CacheSource{API: SubmitSurveyResponseAPI.ID}, api.CacheSource{API: SetSurveyStateAPI.ID})
)
