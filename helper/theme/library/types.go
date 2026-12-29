package library

// 文件职责：定义盒子和设计器共用的本机主题协议。使用：Wails 主题服务。边界：不会序列化真实账户令牌、用户目录或媒体绝对路径。

// Summary 职责：主题库中的一项；使用：列表和版本选择；边界：不含完整配置。
type Summary struct {
	// ID 职责：定位作品；使用：后续操作；边界：仍需核验归属。
	ID string `json:"id"`
	// Name 职责：显示名称；使用：列表；边界：不可作文件路径。
	Name string `json:"name"`
	// Revision 职责：当前修订号；使用：乐观写入；边界：草稿指向原始基线。
	Revision int64 `json:"revision"`
	// Imported 职责：区分是否可重新载入；使用：盒内操作；边界：不暴露原始位置。
	Imported bool `json:"imported"`
	// Updated 职责：展示修改时间；使用：作品列表；边界：毫秒时间戳。
	Updated int64 `json:"updated"`
}

// File 职责：作品或草稿内容；使用：预览和编辑；边界：必须显式提交才能应用。
type File struct {
	// ID 职责：作品标识；使用：选择与编辑；边界：由后端校验。
	ID string `json:"id"`
	// Revision 职责：内容版本；使用：冲突检测；边界：不由用户文件指定。
	Revision int64 `json:"revision"`
	// Content 职责：已规范化 JSON；使用：前端布局；边界：无任意代码。
	Content string `json:"content"`
}

// Review 职责：只读导入预览；使用：确认、补选或取消；边界：不接受来自 UI 的最终内容替换。
type Review struct {
	// Ticket 职责：标识当前预览；使用：确认时提交；边界：会话内一次有效。
	Ticket string `json:"ticket"`
	// Content 职责：展示准备提交的配置；使用：隔离的预览画布；边界：业务动作被禁用。
	Content string `json:"content"`
	// Missing 职责：待补素材列表；使用：调用系统选择框；边界：未补齐禁止提交。
	Missing []string `json:"missing"`
}

// State 职责：同一次本地事务中的作品、已应用版本及操作资格；使用：两个宿主的状态仓库；边界：无权时不返回任何作品。
type State struct {
	// Session 职责：当前本机登录的主题票据；使用：阻止旧页面操作；边界：不是服务器令牌。
	Session string `json:"session"`
	// Level 职责：服务器确认的有效档位编号；使用：入口提示；边界：不能代替操作时的复核。
	Level int64 `json:"level"`
	// Online 职责：说明是否刚通过在线核验；使用：新建、导入和设计器操作；边界：断网仍可切换。
	Online bool `json:"online"`
	// Designer 职责：标识独立宿主；使用：选择前端入口；边界：不能由 URL 修改。
	Designer bool `json:"designer"`
	// AppVersion 职责：在设计和预览中显示当前盒子版本；使用：顶部栏；边界：不查询更新或写入主题文件。
	AppVersion string `json:"appVersion"`
	// AppTheme 职责：让设计器跟随盒子初始日夜模式；使用：授权后只读；边界：设计器切换不回写。
	AppTheme string `json:"appTheme"`
	// SphereParams 职责：同步首页场景的显示参数；使用：设计器按官方规则校正；边界：不提供球壳文件、路径或任意配置读取。
	SphereParams string `json:"sphereParams"`
	// Requested 职责：来自盒内的作品定位；使用：独立窗口首次打开；边界：仍需在本账号中存在。
	Requested string `json:"requested"`
	// Notice 职责：显示离线或入口维护信息；使用：授权提示；边界：不含服务器令牌。
	Notice string `json:"notice"`
	// Works 职责：个人已保存作品；使用：盒内及设计器列表；边界：不含草稿。
	Works []Summary `json:"works"`
	// Drafts 职责：未提交的设计；使用：恢复和冲突提醒；边界：不能直接应用。
	Drafts []Summary `json:"drafts"`
	// Applied 职责：上次确认使用的版本；使用：正式渲染；边界：空时使用官方界面。
	Applied *File `json:"applied"`
}
