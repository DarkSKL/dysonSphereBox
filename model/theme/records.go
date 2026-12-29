package theme

// 文件职责：保存本机账号的主题版本及授权上下文。使用：主题仓库。边界：不存放原始凭据和媒体二进制。

// ThemePermit 职责：最近一次在线核验的本机登录；使用：跨进程交接、离线读取；边界：不能直接授予设计器访问权。
type ThemePermit struct {
	// ID 职责：单行槽位；使用：当前登录；边界：固定为 1。
	ID uint `gorm:"primaryKey;autoIncrement:false"`
	// Session 职责：本次登录随机标识；使用：拒绝过期窗口；边界：不作为远程凭据。
	Session string
	// Owner 职责：服务地址和用户编号的组合摘要；使用：关联本机数据；边界：不可由配置指定。
	Owner string
	// Server 职责：记录实际服务器；使用：切服校验；边界：不含凭据。
	Server string
	// Subject 职责：服务端账号编号；使用：核对赞助主体；边界：不以昵称匹配。
	Subject string
	// Proof 职责：绑定已核验的本地令牌；使用：冷启动断网检查；边界：仅保存摘要。
	Proof string
	// Level 职责：最后一次核验的生效档位；使用：离线读取；边界：不能据此授权新作品。
	Level int64
}

// ThemeWork 职责：保存个人作品最新正式版本；使用：导入、保存及切换；边界：与当前应用快照解耦。
type ThemeWork struct {
	// ID 职责：本地作品编号；使用：定位作品；边界：仍须校验归属。
	ID string `gorm:"primaryKey"`
	// Owner 职责：隔离用户；使用：所有读写操作；边界：换服后不同。
	Owner string `gorm:"index"`
	// Name 职责：作品名称；使用：列表展示；边界：不参与文件路径。
	Name string
	// Revision 职责：作品修订号；使用：并发保存；边界：冲突不能覆盖。
	Revision int64
	// Document 职责：已校验的主题 JSON；使用：加载时解析；边界：不含外部地址。
	Document string
	// Source 职责：本机导入文件位置；使用：用户主动重新载入；边界：仅后端可读，不自动跟踪。
	Source string
	// UpdatedAt 职责：最近提交时间；使用：排序；边界：毫秒值不作版本比较。
	UpdatedAt int64 `gorm:"autoUpdateTime:milli"`
}

// ThemeRevision 职责：保留作品最近的历史版本；使用：覆盖前写入、恢复前单独预览；边界：不存储导入路径和账号凭据。
type ThemeRevision struct {
	// Owner 职责：绑定账号；使用：查询与清理；边界：不读其他账号版本。
	Owner string `gorm:"primaryKey"`
	// WorkID 职责：标识原作品；使用：限定恢复目标；边界：不能挪作其他作品。
	WorkID string `gorm:"primaryKey"`
	// Revision 职责：原修订号；使用：历史列表与精确恢复；边界：恢复时分配新的修订号。
	Revision int64 `gorm:"primaryKey;autoIncrement:false"`
	// Name 职责：显示当时的标题；使用：历史列表；边界：不是路径。
	Name string
	// Document 职责：保存当时的布局；使用：恢复；边界：媒体仍引用账号下同一份副本。
	Document string
	// SavedAt 职责：记录原保存时间；使用：列表显示；边界：毫秒时间戳。
	SavedAt int64
}

// ThemeAsset 职责：登记本账号由应用写入的媒体；使用：回收无引用的本机副本；边界：不扫描或接管用户自行放入的文件。
type ThemeAsset struct {
	// Owner 职责：保存所属账号；使用：按库回收；边界：无跨账号引用。
	Owner string `gorm:"primaryKey"`
	// Ref 职责：保存受管相对文件名；使用：核对引用；边界：绝不存储源路径。
	Ref string `gorm:"primaryKey"`
	// UpdatedAt 职责：记录最近导入或失去引用的时间；使用：延迟回收；边界：避免干扰正在编辑的图层。
	UpdatedAt int64 `gorm:"autoUpdateTime:milli"`
}

// ThemeDraft 职责：保存独立设计器的未提交内容；使用：崩溃和退出恢复；边界：不被正式渲染器读取。
type ThemeDraft struct {
	// ID 职责：对应作品或未保存草稿编号；使用：恢复编辑；边界：按所有者隔离。
	ID string `gorm:"primaryKey"`
	// Owner 职责：原账号归属；使用：草稿查询；边界：不可迁给下一登录。
	Owner string `gorm:"index"`
	// Name 职责：标题；使用：恢复列表；边界：不作文件名。
	Name string
	// Revision 职责：编辑时的正式版本；使用：冲突检查；边界：新建为零。
	Revision int64
	// Document 职责：草稿描述；使用：编辑器恢复；边界：必须再次验证才能发布到本机。
	Document string
	// UpdatedAt 职责：最后暂存时间；使用：恢复排序；边界：不改变正式版本。
	UpdatedAt int64 `gorm:"autoUpdateTime:milli"`
}

// ThemeSelection 职责：每个账号已确认应用的完整快照；使用：启动和恢复；边界：编辑中保存新版本不会自动替换。
type ThemeSelection struct {
	// Owner 职责：账号唯一键；使用：单账号单一选择；边界：无记录即使用官方页面。
	Owner string `gorm:"primaryKey"`
	// WorkID 职责：关联作品；使用：标记当前主题；边界：删除该作品时同步清理。
	WorkID string
	// Revision 职责：实际应用版本；使用：识别可用更新；边界：可以落后于最新版本。
	Revision int64
	// Document 职责：已确认的配置；使用：离线启动；边界：不引用原文件。
	Document string
}
